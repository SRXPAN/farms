package main

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"debug/pe"
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"path"
	"slices"
	"strings"

	"farms/internal/components"
)

// Libraries of a fresh Windows 10 x64. The media ones (mf, mfplat, mfreadwrite) are absent only from its N editions.
// The Visual C++ runtime is not here on purpose: the PC of a developer always has it, the PC of a buyer may not.
const windowsLibraries = ` advapi32.dll avicap32.dll avrt.dll bcrypt.dll bcryptprimitives.dll cabinet.dll comctl32.dll comdlg32.dll crypt32.dll d3d11.dll dbghelp.dll dxgi.dll gdi32.dll imm32.dll iphlpapi.dll kernel32.dll mf.dll mfplat.dll mfreadwrite.dll msi.dll msimg32.dll msvcrt.dll ncrypt.dll netapi32.dll ntdll.dll ole32.dll oleaut32.dll psapi.dll rpcrt4.dll secur32.dll setupapi.dll shell32.dll shlwapi.dll user32.dll userenv.dll version.dll winmm.dll ws2_32.dll `

// binaries holds what one component brings and what its programs ask Windows for.
type binaries struct {
	has   map[string]bool
	needs map[string]string // library -> the first file that asks for it
}

// each walks the entries of an archive the installer would take.
func each(name string, f components.File, visit func(entry string, size int64, r io.Reader) error) error {
	if f.Strip != "" {
		in, err := os.Open(name)
		if err != nil {
			return err
		}
		defer in.Close()
		gz, err := gzip.NewReader(in)
		if err != nil {
			return err
		}
		for t := tar.NewReader(gz); ; {
			h, err := t.Next()
			if err == io.EOF {
				return nil
			}
			if err != nil {
				return err
			}
			if err := visit(h.Name, h.Size, t); err != nil {
				return err
			}
		}
	}
	z, err := zip.OpenReader(name)
	if err != nil {
		return err
	}
	defer z.Close()
	for _, e := range z.File {
		if _, wanted := f.Pick[e.Name]; !wanted && len(f.Pick) > 0 {
			continue
		}
		r, err := e.Open()
		if err != nil {
			return err
		}
		if err := visit(e.Name, int64(e.UncompressedSize64), r); err != nil {
			_ = r.Close()
			return err
		}
		_ = r.Close()
	}
	return nil
}

// scan adds the programs and libraries of one archive.
func (b *binaries) scan(entry string, r io.Reader) error {
	base := strings.ToLower(path.Base(entry))
	if !slices.Contains([]string{".dll", ".pyd", ".exe"}, path.Ext(base)) {
		return nil
	}
	raw, err := io.ReadAll(r)
	if err != nil {
		return err
	}
	if b.has == nil {
		b.has, b.needs = map[string]bool{}, map[string]string{}
	}
	list, other, err := imported(raw)
	if err != nil {
		return fmt.Errorf("%s: %w", entry, err)
	}
	if other { // a helper for another processor, for example the launchers of pip for ARM
		return nil
	}
	b.has[base] = true
	for _, lib := range list {
		if b.needs[lib] == "" {
			b.needs[lib] = entry
		}
	}
	return nil
}

// missing names the libraries neither Windows, nor the component, nor the components it needs would give.
func (b binaries) missing(from ...binaries) []string {
	var out []string
	for lib, by := range b.needs {
		if strings.HasPrefix(lib, "api-ms-win-") || strings.Contains(windowsLibraries, " "+lib+" ") || b.has[lib] ||
			slices.ContainsFunc(from, func(o binaries) bool { return o.has[lib] }) {
			continue
		}
		out = append(out, fmt.Sprintf("%s (потрібна для %s)", lib, path.Base(by)))
	}
	slices.Sort(out)
	return out
}

// imported reads the import table. debug/pe itself loses the names that delvewheel has moved to another section.
func imported(raw []byte) (libs []string, other bool, err error) {
	f, err := pe.NewFile(bytes.NewReader(raw))
	if err != nil {
		return nil, false, err
	}
	head, ok := f.OptionalHeader.(*pe.OptionalHeader64)
	if !ok || f.Machine != pe.IMAGE_FILE_MACHINE_AMD64 {
		return nil, true, nil
	}
	at := func(rva uint32) []byte {
		for _, s := range f.Sections {
			if rva >= s.VirtualAddress && rva-s.VirtualAddress < s.Size {
				if from := uint64(s.Offset) + uint64(rva-s.VirtualAddress); from < uint64(len(raw)) {
					return raw[from:]
				}
			}
		}
		return nil
	}
	table := at(head.DataDirectory[pe.IMAGE_DIRECTORY_ENTRY_IMPORT].VirtualAddress)
	for ; len(table) >= 20; table = table[20:] {
		rva := binary.LittleEndian.Uint32(table[12:])
		if rva == 0 {
			break
		}
		name := at(rva)
		end := bytes.IndexByte(name, 0)
		if end <= 0 {
			return nil, false, fmt.Errorf("таблицю імпорту не прочитано")
		}
		libs = append(libs, strings.ToLower(string(name[:end])))
	}
	return libs, false, nil
}
