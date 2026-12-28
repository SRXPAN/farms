package main

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"farms/internal/components"
	"farms/internal/update"
)

// A kit nobody could install must not leave the PC of the developer.
func TestKitRefusesWhatABuyerWouldRefuse(t *testing.T) {
	root := t.TempDir()
	dir, out := filepath.Join(root, "resources"), filepath.Join(root, "out")
	put := func(name, text string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(name, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	key := filepath.Join(root, "other.key")
	put(key, base64.StdEncoding.EncodeToString(make([]byte, ed25519.SeedSize)))
	put(filepath.Join(root, "desktop", "changes.json"), `{"1.1.0":["Швидше"]}`)
	put(filepath.Join(dir, "factory.exe"), "core")
	put(filepath.Join(dir, "Frankenstein.exe"), "shell")
	for _, name := range []string{"config/components.json", "config/components.json.sig"} {
		raw, err := os.ReadFile(filepath.Join("..", "..", name))
		if err != nil {
			t.Fatal(err)
		}
		put(filepath.Join(dir, filepath.FromSlash(name)), string(raw))
	}
	pack := components.Pack{Version: "1.1.0"}
	for _, name := range []string{"config/components.json", "config/components.json.sig"} {
		st, _ := os.Stat(filepath.Join(dir, filepath.FromSlash(name)))
		sum, _ := components.Hash(filepath.Join(dir, filepath.FromSlash(name)))
		pack.Files = append(pack.Files, components.PackFile{Path: name, Size: st.Size(), SHA256: sum})
	}
	raw, _ := json.Marshal(pack)
	put(filepath.Join(dir, components.PackName), string(raw))

	make := func(version, from, key string) error {
		return kit(root, dir, filepath.Join(dir, "Frankenstein.exe"), version, from, key, out)
	}
	for name, c := range map[string]struct{ version, from, key, want string }{
		"чужий ключ":      {"1.1.0", "1.0.0", key, update.ErrUntrusted.Error()},
		"немає змін":      {"1.2.0", "1.0.0", key, ""},
		"немає ключа":     {"1.1.0", "1.0.0", "", "FRANKENSTEIN_RELEASE_KEY"},
		"немає меж":       {"1.1.0", "", key, "-from"},
		"зіпсований ключ": {"1.1.0", "1.0.0", filepath.Join(dir, "factory.exe"), "ключа пошкоджено"},
	} {
		if err := make(c.version, c.from, c.key); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if left, _ := filepath.Glob(filepath.Join(out, "Frankenstein-Update-*")); len(left) > 0 {
		t.Fatal("файл для покупця все-таки з’явився:", left)
	}
}
