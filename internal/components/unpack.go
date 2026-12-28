package components

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// placed is one installed file: what a later check compares the disk with.
type placed struct {
	Path   string `json:"p"` // relative to the target
	Size   int64  `json:"s"`
	SHA256 string `json:"h"`
}

// unpack writes the wanted entries of one archive below dst. where names the place of an entry, "" leaves it out.
func unpack(archive, dst string, where func(name string) string) ([]placed, error) {
	head := make([]byte, 2)
	f, err := os.Open(archive)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if _, err := io.ReadFull(f, head); err != nil {
		return nil, fmt.Errorf("порожній архів: %w", err)
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	var out []placed
	put := func(name string, r io.Reader) error {
		name = strings.ReplaceAll(name, `\`, "/")
		to := where(name)
		if to == "" || strings.HasSuffix(to, ".pyc") { // Python writes its own compiled copies, ours would look damaged later
			return nil
		}
		item, err := write(dst, to, r)
		if err == nil {
			out = append(out, item)
		}
		return err
	}
	if bytes.Equal(head, []byte{0x1f, 0x8b}) {
		err := eachTar(f, put)
		return out, err
	}
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	z, err := zip.NewReader(f, info.Size())
	if err != nil {
		return nil, fmt.Errorf("архів не читається: %w", err)
	}
	for _, entry := range z.File {
		if entry.FileInfo().IsDir() {
			continue
		}
		if !entry.Mode().IsRegular() {
			return nil, fmt.Errorf("архів містить посилання: %s", entry.Name)
		}
		r, err := entry.Open()
		if err != nil {
			return nil, err
		}
		err = put(entry.Name, r)
		_ = r.Close()
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

func eachTar(f io.Reader, put func(string, io.Reader) error) error {
	gz, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer gz.Close()
	t := tar.NewReader(gz)
	for {
		h, err := t.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		switch h.Typeflag {
		case tar.TypeReg:
			if err := put(h.Name, t); err != nil {
				return err
			}
		case tar.TypeDir, tar.TypeXGlobalHeader:
		default:
			return fmt.Errorf("архів містить посилання: %s", h.Name)
		}
	}
}

// write puts one file below dst and refuses a name that leads out of it.
func write(dst, name string, r io.Reader) (placed, error) {
	if !inside(name) {
		return placed{}, fmt.Errorf("архів виходить за межі папки: %s", name)
	}
	full := filepath.Join(dst, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		return placed{}, diskError(err)
	}
	f, err := os.OpenFile(full, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return placed{}, diskError(err)
	}
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, h), r)
	err = errors.Join(err, f.Close())
	if err != nil {
		return placed{}, diskError(err)
	}
	return placed{Path: name, Size: n, SHA256: hex.EncodeToString(h.Sum(nil))}, nil
}

func inside(name string) bool {
	return name != "" && name == path.Clean(name) && !path.IsAbs(name) && name != ".." && !strings.HasPrefix(name, "../") && !strings.ContainsAny(name, `\:`)
}

// archivePlace takes the listed entries or everything below one folder.
func archivePlace(f File) func(string) string {
	return func(name string) string {
		if to, ok := f.Pick[name]; ok {
			return to
		}
		if rest, ok := strings.CutPrefix(name, f.Strip+"/"); ok && f.Strip != "" {
			return rest
		}
		return ""
	}
}

const sitePackages = "Lib/site-packages"

// wheelPlace follows the format of Python packages. Command line shortcuts are left out: the farm starts none of them.
func wheelPlace(name string) string {
	top, rest, ok := strings.Cut(name, "/")
	if !ok || !strings.HasSuffix(top, ".data") {
		return sitePackages + "/" + name
	}
	kind, rest, _ := strings.Cut(rest, "/")
	switch {
	case rest == "":
		return ""
	case kind == "purelib" || kind == "platlib":
		return sitePackages + "/" + rest
	case kind == "data":
		return rest
	}
	return ""
}
