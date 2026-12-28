package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"farms/internal/components"
)

func TestSetupCommandAsksForConsent(t *testing.T) {
	program, root := t.TempDir(), filepath.Join(t.TempDir(), "Ферма Івана")
	if err := os.CopyFS(filepath.Join(program, "config"), os.DirFS(filepath.Join("..", "..", "config"))); err != nil {
		t.Fatal(err)
	}
	pack, err := components.ListPack(program, "test")
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(pack)
	if err := os.WriteFile(filepath.Join(program, components.PackName), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	var out, bad bytes.Buffer
	if code := runSetup([]string{"--root", root, "--package", program, "--install", "base,voice-uk"}, &out, &bad); code != 1 {
		t.Fatal(code, bad.String())
	}
	if !strings.Contains(bad.String(), "--accept-licenses") || !strings.Contains(out.String(), "GPL-3.0-or-later") || !strings.Contains(out.String(), "патентних прав") {
		t.Fatal(out.String(), bad.String())
	}
	if found, _ := filepath.Glob(filepath.Join(root, "tools", ".components", "downloads", "*")); len(found) != 0 {
		t.Fatal("завантажено без згоди", found)
	}
	bad.Reset()
	if code := runSetup([]string{"--root", filepath.Join("..", ".."), "--install", "all", "--accept-licenses"}, &out, &bad); code != 1 || !strings.Contains(bad.String(), "робоча копія") {
		t.Fatal("робоча копія має лишитися без змін", code, bad.String())
	}
	if code := runSetup([]string{"зайве"}, &out, &bad); code != 2 {
		t.Fatal(code)
	}
}
