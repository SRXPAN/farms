package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"farms/internal/config"
	"farms/internal/vault"
)

func TestSecretsCommand(t *testing.T) {
	if !vault.Supported {
		t.Skip("лише Windows")
	}
	root := t.TempDir()
	const key = "cli-marker-0123456789"
	write := func(name, text string) {
		t.Helper()
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(".env", "PEXELS_API_KEY="+key+"\nLLM_MODEL=m\n")
	write("go/clean.txt", "nothing")
	run := func(want int, args ...string) string {
		t.Helper()
		var out, bad bytes.Buffer
		if code := runSecrets(append(args, "--root", root), &out, &bad); code != want {
			t.Fatal(args, code, out.String(), bad.String())
		}
		text := out.String() + bad.String()
		if strings.Contains(text, key) {
			t.Fatal("команда надрукувала ключ", args)
		}
		return text
	}
	if text := run(0, "status"); !strings.Contains(text, "Відкритим текстом: PEXELS_API_KEY") {
		t.Fatal(text)
	}
	run(0, "protect")
	if raw, _ := os.ReadFile(filepath.Join(root, ".env")); bytes.Contains(raw, []byte(key)) {
		t.Fatal("ключ лишився у .env")
	}
	if text := run(0, "status"); !strings.Contains(text, "Захищено: PEXELS_API_KEY") {
		t.Fatal(text)
	}
	// A folder for somebody else is looked through with the protected keys as well.
	run(0, "find", "--dir", filepath.Join(root, "go"))
	write("go/leak.json", `{"a":"`+key+`"}`)
	if text := run(1, "find", "--dir", filepath.Join(root, "go")); !strings.Contains(text, "leak.json") || strings.Contains(text, "clean.txt") {
		t.Fatal(text)
	}
	run(2, "find", "--dir", filepath.Join(root, "absent"))
	run(0, "service-on")
	if !vault.HasService(filepath.Join(root, ".env")) {
		t.Fatal("немає копії для служби")
	}
	run(0, "service-off")
	run(0, "unprotect")
	if cfg, err := config.Load(filepath.Join(root, ".env")); err != nil || cfg.Value("PEXELS_API_KEY") != key || cfg.Source("PEXELS_API_KEY") != config.SourceFile {
		t.Fatal("відкат втратив ключ", err)
	}
	run(2, "strange")
}
