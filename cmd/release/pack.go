package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"

	"farms/internal/components"
)

// pack gathers the version files of a Setup: settings, the code of the base adapters and the fonts. Programs, voices and
// Python packages are not inside, the buyer downloads them after seeing their terms.
func pack(root, dir, version string) error {
	if dir == "" || version == "" {
		return errors.New("вкажіть -dir і -version")
	}
	sources := append([]string{".env.example", "config", "data/assets/fonts"}, components.BaseAdapters...)
	for _, name := range sources {
		if err := copyTree(root, dir, name); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
	}
	if err := buyerDefaults(filepath.Join(dir, ".env.example")); err != nil {
		return err
	}
	if _, err := os.Stat(filepath.Join(dir, "licenses")); err != nil {
		if err := licenses(root, filepath.Join(dir, "licenses", "THIRD-PARTY.txt")); err != nil {
			return err
		}
	}
	list, err := components.ListPack(dir, version)
	if err != nil {
		return err
	}
	raw, err := json.MarshalIndent(list, "", " ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, components.PackName), raw, 0o644); err != nil {
		return err
	}
	fmt.Printf("Файлів версії: %d\n", len(list.Files))
	if bad := components.CheckRelease(dir); len(bad) > 0 {
		return errors.Join(bad...)
	}
	return nil
}

// buyerDefaults keeps a new farm on the voices of this PC: Edge is a network service without terms for commercial use.
func buyerDefaults(name string) error {
	raw, err := os.ReadFile(name)
	if err != nil {
		return err
	}
	text := strings.Replace(string(raw), "\nTTS_PROVIDER=auto", "\nTTS_PROVIDER=local", 1)
	if text == string(raw) {
		return errors.New(".env.example: немає TTS_PROVIDER=auto")
	}
	return os.WriteFile(name, []byte(text), 0o644)
}

func copyTree(root, dir, name string) error {
	return filepath.WalkDir(filepath.Join(root, filepath.FromSlash(name)), func(full string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, full)
		if err != nil {
			return err
		}
		if development(path.Clean(filepath.ToSlash(rel)), d.IsDir()) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		target := filepath.Join(dir, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("посилання не пакується: %s", rel)
		}
		raw, err := os.ReadFile(full)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		return os.WriteFile(target, raw, 0o644)
	})
}

// development names what only a developer needs: tests, caches and the environments of this PC.
func development(name string, folder bool) bool {
	base := path.Base(name)
	if folder {
		return base == "tests" || base == "__pycache__" || strings.HasPrefix(base, ".")
	}
	return strings.HasPrefix(base, "test_") || strings.HasSuffix(base, ".pyc") || strings.HasSuffix(base, ".part")
}
