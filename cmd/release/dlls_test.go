package main

import (
	"archive/zip"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"

	"farms/internal/components"
)

// A clean Windows has no Visual C++ runtime: speech did not start there although every PC of a developer ran it.
func TestMissingLibraryIsFoundBeforeRelease(t *testing.T) {
	if runtime.GOOS != "windows" || runtime.GOARCH != "amd64" {
		t.Skip("потрібна програма Windows x64")
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	program, err := os.ReadFile(self)
	if err != nil {
		t.Fatal(err)
	}
	needy := regexp.MustCompile(`(?i)kernel32\.dll`).ReplaceAll(program, []byte("msvcp140.dll")) // the linker chooses the case
	scan := func(files map[string][]byte, pick map[string]string) binaries {
		t.Helper()
		name := filepath.Join(t.TempDir(), "x.whl")
		out, err := os.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		z := zip.NewWriter(out)
		for entry, raw := range files {
			w, _ := z.Create(entry)
			_, _ = w.Write(raw)
		}
		if err := z.Close(); err != nil {
			t.Fatal(err)
		}
		_ = out.Close()
		var b binaries
		if err := each(name, components.File{Pick: pick}, func(entry string, _ int64, r io.Reader) error { return b.scan(entry, r) }); err != nil {
			t.Fatal(err)
		}
		return b
	}
	if got := scan(map[string][]byte{"a/plain.pyd": program, "a/readme.txt": []byte("x")}, nil).missing(); len(got) != 0 {
		t.Fatalf("бібліотеки Windows названо відсутніми: %v", got)
	}
	speech := scan(map[string][]byte{"onnxruntime/capi/engine.pyd": needy}, nil)
	if got := speech.missing(); len(got) != 1 || !strings.HasPrefix(got[0], "msvcp140.dll") || !strings.Contains(got[0], "engine.pyd") {
		t.Fatalf("відсутню бібліотеку не названо: %v", got)
	}
	runtimeWheel := map[string][]byte{"data/msvcp140.dll": program, "data/other.dll": program}
	if got := speech.missing(scan(runtimeWheel, map[string]string{"data/msvcp140.dll": "msvcp140.dll"})); len(got) != 0 {
		t.Fatalf("бібліотеку з Python не зараховано: %v", got)
	}
	if got := speech.missing(scan(runtimeWheel, map[string]string{"data/other.dll": "other.dll"})); len(got) != 1 {
		t.Fatalf("невибраний файл архіву зараховано: %v", got)
	}
}

// The list that goes to the buyer carries the runtime next to python.exe, where every environment finds it.
func TestListCarriesTheRuntime(t *testing.T) {
	c, err := components.Load(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	python, _ := c.Find("python")
	var names []string
	for _, f := range python.Files {
		for _, to := range f.Pick {
			names = append(names, to)
		}
	}
	for _, want := range []string{"msvcp140.dll", "msvcp140_1.dll"} {
		if !slices.Contains(names, want) {
			t.Fatalf("у компоненті Python немає %s", want)
		}
	}
}
