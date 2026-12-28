package components

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func files(t *testing.T, root string, list map[string]string) {
	t.Helper()
	for name, text := range list {
		full := filepath.Join(root, filepath.FromSlash(name))
		if err := errors.Join(os.MkdirAll(filepath.Dir(full), 0o755), os.WriteFile(full, []byte(text), 0o644)); err != nil {
			t.Fatal(err)
		}
	}
}

func text(root, name string) string {
	raw, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(name)))
	if err != nil {
		return "-"
	}
	return string(raw)
}

func program(t *testing.T, version string, list map[string]string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "Програма "+version)
	files(t, dir, list)
	p, err := ListPack(dir, version)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(p)
	files(t, dir, map[string]string{PackName: string(raw)})
	return dir
}

func TestAVersionReplacesItsFilesAndNotTheData(t *testing.T) {
	root := filepath.Join(t.TempDir(), "Іван", "дані")
	one := program(t, "1", map[string]string{"config/a.txt": "a1", "config/old.txt": "old", "config/mine.txt": "m1", "adapters/x/y/main.py": "p1", "factory.exe": "core", ".env.example": "K=1"})
	if err := Sync(one, root, false); err != nil {
		t.Fatal(err)
	}
	if !Managed(root) || text(root, "adapters/x/y/main.py") != "p1" || text(root, "factory.exe") != "-" {
		t.Fatal("the first version did not arrive, or the core was copied into the data")
	}
	if text(root, ".env") != "K=1" {
		t.Fatal("a new farm needs its settings")
	}
	files(t, root, map[string]string{"data/factory.db": "projects", ".env": "K=secret", "config/mine.txt": "changed by the buyer", "adapters/x/y/.venv/lib.py": "env"})
	if err := Sync(one, root, false); err != nil || text(root, "config/mine.txt") != "changed by the buyer" {
		t.Fatal("an ordinary start must not undo a change", err)
	}
	if err := os.Remove(filepath.Join(root, "config", "a.txt")); err != nil {
		t.Fatal(err)
	}
	if err := Sync(one, root, false); err != nil || text(root, "config/a.txt") != "a1" {
		t.Fatal("a lost version file comes back", err)
	}
	two := program(t, "2", map[string]string{"config/a.txt": "a2", "config/mine.txt": "m2", "adapters/x/y/main.py": "p2", ".env.example": "K=2"})
	if err := Sync(two, root, false); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{"config/a.txt": "a2", "config/mine.txt": "m2", "config/old.txt": "-", "adapters/x/y/main.py": "p2",
		"data/factory.db": "projects", ".env": "K=secret", "adapters/x/y/.venv/lib.py": "env"} {
		if got := text(root, name); got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
	kept, _ := filepath.Glob(filepath.Join(root, "backups", "version-files", "*", "config", "mine.txt"))
	if len(kept) != 1 {
		t.Fatal("the change of the buyer is lost", kept)
	}
}

func TestADamagedProgramSaysSo(t *testing.T) {
	root := t.TempDir()
	dir := program(t, "1", map[string]string{"config/a.txt": "a1"})
	files(t, dir, map[string]string{"config/a.txt": "cut"})
	if err := Sync(dir, root, false); !errors.Is(err, ErrPack) || text(root, "config/a.txt") != "-" {
		t.Fatal(err)
	}
	if err := Sync(t.TempDir(), root, false); !errors.Is(err, ErrPack) {
		t.Fatal(err)
	}
	files(t, dir, map[string]string{PackName: `{"files":[{"path":"data/factory.db"}]}`})
	if err := Sync(dir, root, false); !errors.Is(err, ErrPack) {
		t.Fatal("a list may not name the data:", err)
	}
}

func TestACheckoutIsLeftAlone(t *testing.T) {
	root := t.TempDir()
	files(t, root, map[string]string{"go.mod": "module farms", "config/a.txt": "work of the developer"})
	if err := Sync(program(t, "1", map[string]string{"config/a.txt": "a1"}), root, true); err != nil || Managed(root) || text(root, "config/a.txt") != "work of the developer" {
		t.Fatal("the version files of a package reached a checkout", err)
	}
}

func TestAFarmNextToTheProgram(t *testing.T) { // version 0.1 kept the data in the folder of the program
	dir := program(t, "1", map[string]string{"config/a.txt": "a1"})
	files(t, dir, map[string]string{"data/factory.db": "projects"})
	if err := Sync(dir, dir, false); err != nil || !Managed(dir) || text(dir, "data/factory.db") != "projects" || text(dir, "config/a.txt") != "a1" {
		t.Fatal(err)
	}
}
