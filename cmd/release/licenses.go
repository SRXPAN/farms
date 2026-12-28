package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
)

type library struct{ Name, Version, License, Dir string }

// licenses writes the texts the MIT, BSD, Apache and MPL parts of the core and of the window ask to be passed on.
func licenses(root, out string) error {
	if out == "" {
		return errors.New("вкажіть -out")
	}
	list, err := goLibraries(root)
	if err != nil {
		return err
	}
	crates, err := crateLibraries(filepath.Join(root, "desktop", "src-tauri"))
	if err != nil {
		return err
	}
	list = append(list, crates...)
	var b strings.Builder
	b.WriteString("Frankenstein складається з власного коду та цих бібліотек. Джерела кожної доступні за назвою й версією на pkg.go.dev або crates.io.\n")
	texts := map[string][]string{}
	var order []string
	for _, l := range list {
		text := licenseText(l.Dir)
		if text == "" {
			text = "Ліцензія: " + l.License + "\n"
		}
		if texts[text] == nil {
			order = append(order, text)
		}
		texts[text] = append(texts[text], fmt.Sprintf("%s %s (%s)", l.Name, l.Version, l.License))
	}
	for _, text := range order {
		b.WriteString("\n" + strings.Repeat("=", 80) + "\n" + strings.Join(texts[text], "\n") + "\n\n" + text)
	}
	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
		return err
	}
	fmt.Printf("Бібліотек: %d\n", len(list))
	return os.WriteFile(out, []byte(b.String()), 0o644)
}

func goLibraries(root string) ([]library, error) {
	cmd := exec.Command("go", "list", "-deps", "-f", "{{with .Module}}{{if not .Main}}{{.Path}}\t{{.Version}}\t{{.Dir}}{{end}}{{end}}", "./cmd/factory")
	cmd.Dir, cmd.Stderr = root, os.Stderr
	raw, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("go list: %w", err)
	}
	lines := strings.Split(strings.TrimSpace(strings.ReplaceAll(string(raw), "\r", "")), "\n")
	slices.Sort(lines)
	var out []library
	for _, line := range slices.Compact(lines) {
		if p := strings.Split(line, "\t"); len(p) == 3 {
			out = append(out, library{p[0], p[1], "див. текст", p[2]})
		}
	}
	env, err := exec.Command("go", "env", "GOROOT", "GOVERSION").Output()
	if err != nil {
		return nil, err
	}
	p := strings.Fields(string(env))
	return append([]library{{"go", p[len(p)-1], "BSD-3-Clause", strings.TrimSpace(strings.SplitN(string(env), "\n", 2)[0])}}, out...), nil
}

func crateLibraries(dir string) ([]library, error) {
	cmd := exec.Command("cargo", "metadata", "--format-version", "1", "--locked", "--offline", "--filter-platform", "x86_64-pc-windows-msvc")
	cmd.Dir, cmd.Stderr = dir, os.Stderr
	raw, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("cargo metadata: %w", err)
	}
	var meta struct {
		Packages []struct {
			Name, Version, License, Source string
			Manifest                       string `json:"manifest_path"`
		}
	}
	if err := json.Unmarshal(raw, &meta); err != nil {
		return nil, err
	}
	var out []library
	for _, p := range meta.Packages {
		if p.Source != "" {
			out = append(out, library{p.Name, p.Version, p.License, filepath.Dir(p.Manifest)})
		}
	}
	return out, nil
}

func licenseText(dir string) string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}
	var b strings.Builder
	for _, e := range entries {
		upper := strings.ToUpper(e.Name())
		if e.IsDir() || !strings.HasPrefix(upper, "LICEN") && !strings.HasPrefix(upper, "COPYING") && !strings.HasPrefix(upper, "NOTICE") {
			continue
		}
		if raw, err := os.ReadFile(filepath.Join(dir, e.Name())); err == nil {
			b.WriteString(strings.TrimSpace(strings.ReplaceAll(string(raw), "\r\n", "\n")) + "\n\n")
		}
	}
	return b.String()
}
