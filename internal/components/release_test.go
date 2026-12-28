package components

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"farms/internal/runner"
)

const checkoutRoot = "../.."

// The gate of a release: this test fails before a Setup without one of its parts can be built.
func TestNothingIsMissingBeforeSetup(t *testing.T) {
	if bad := CheckRelease(checkoutRoot); len(bad) > 0 {
		t.Fatal(errors.Join(bad...))
	}
}

func TestAMissingPartIsNamed(t *testing.T) {
	c, err := Load(checkoutRoot)
	if err != nil {
		t.Fatal(err)
	}
	copyOf := func() Catalog {
		out := c
		out.Components = nil
		for _, x := range c.Components {
			x.Files = append([]File(nil), x.Files...)
			out.Components = append(out.Components, x)
		}
		return out
	}
	part := func(c *Catalog, id string) *Component {
		for i := range c.Components {
			if c.Components[i].ID == id {
				return &c.Components[i]
			}
		}
		t.Fatal(id)
		return nil
	}
	drop := func(c *Catalog, id string) {
		for i, x := range c.Components {
			if x.ID == id {
				c.Components = append(c.Components[:i], c.Components[i+1:]...)
				return
			}
		}
	}
	for name, tc := range map[string]struct {
		change func(*Catalog)
		want   string
	}{
		"ffmpeg":      {func(c *Catalog) { drop(c, "ffmpeg") }, "компонента ffmpeg"},
		"environment": {func(c *Catalog) { drop(c, "speech") }, "adapters/mutator/tts немає середовища"},
		"package": {func(c *Catalog) {
			x := part(c, "montage")
			for i, f := range x.Files {
				if strings.HasPrefix(wheelName(f), "pysubs2") {
					x.Files = append(x.Files[:i], x.Files[i+1:]...)
					return
				}
			}
		}, "код імпортує pysubs2"},
		"transitive": {func(c *Catalog) { x := part(c, "montage"); x.Files = x.Files[1:] }, "немає пакета annotated_types"},
		"old lock":   {func(c *Catalog) { part(c, "footage").LockSHA256 = strings.Repeat("0", 64) }, "uv.lock змінено"},
		"weights":    {func(c *Catalog) { f := &part(c, "voice-uk").Files[2]; f.SHA256 = strings.Repeat("0", 64) }, "не той, що перевірено"},
		"no check":   {func(c *Catalog) { part(c, "speech").Check = nil }, "пробного запуску"},
		"research voice": {func(c *Catalog) {
			part(c, "voice-uk").Files[2] = File{Name: "en_US-lessac-medium.onnx", SHA256: "5efe09e69902187827af646e1a6e9d269dee769f9877d17b16b1b46eeaaf019f"}
		}, "лише для досліджень"},
	} {
		changed := copyOf()
		tc.change(&changed)
		if got := errors.Join(checkRelease(checkoutRoot, changed)...); got == nil || !strings.Contains(got.Error(), tc.want) {
			t.Errorf("%s: %v", name, got)
		}
	}
}

func TestAPackageWithoutAnAdapterIsNotReleased(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{CatalogPath, SignaturePath, "config/models_manifest.json"} {
		raw, err := os.ReadFile(filepath.Join(checkoutRoot, filepath.FromSlash(name)))
		if err != nil {
			t.Fatal(err)
		}
		files(t, dir, map[string]string{name: string(raw)})
	}
	got := errors.Join(CheckRelease(dir)...)
	if got == nil || !strings.Contains(got.Error(), "немає adapters/mutator/tts/main.py") {
		t.Fatal(got)
	}
}

func TestImportsOfAnAdapter(t *testing.T) {
	dir := t.TempDir()
	files(t, dir, map[string]string{"main.py": "import json, cv2 as c, own\nfrom PIL.Image import open\ntry:\n    import rembg\nexcept ImportError: pass\n", "own.py": "import os\n", "test_x.py": "import pytest\n"})
	got, err := imports(dir)
	if err != nil || strings.Join(got, " ") != "PIL cv2 rembg" {
		t.Fatal(got, err)
	}
}

func TestTheRightWheelIsTaken(t *testing.T) {
	lock := `version = 1

[[package]]
name = "adapter"
version = "0.1.0"
source = { virtual = "." }
dependencies = [
    { name = "a", extra = ["fast"] },
    { name = "w", marker = "sys_platform == 'win32'" },
]

[package.dev-dependencies]
dev = [
    { name = "pytest" },
]

[[package]]
name = "a"
version = "1"
source = { registry = "https://pypi.org/simple" }
wheels = [
    { url = "https://x/a-1-cp311-cp311-manylinux_x86_64.whl", hash = "sha256:` + strings.Repeat("1", 64) + `", size = 1, upload-time = "x" },
    { url = "https://x/a-1-cp38-abi3-win_amd64.whl", hash = "sha256:` + strings.Repeat("2", 64) + `", size = 2 },
    { url = "https://x/a-1-cp311-cp311-win_amd64.whl", hash = "sha256:` + strings.Repeat("3", 64) + `", size = 3 },
]

[package.optional-dependencies]
fast = [
    { name = "b" },
]

[[package]]
name = "b"
version = "2"
source = { registry = "https://pypi.org/simple" }
wheels = [
    { url = "https://x/b-2-cp312-abi3-win_amd64.whl", hash = "sha256:` + strings.Repeat("4", 64) + `", size = 4 },
    { url = "https://x/b-2-py3-none-any.whl", hash = "sha256:` + strings.Repeat("5", 64) + `", size = 5 },
]

[[package]]
name = "w"
version = "3"
source = { registry = "https://pypi.org/simple" }
wheels = [
    { url = "https://x/w-3-py3-none-win_amd64.whl", hash = "sha256:` + strings.Repeat("6", 64) + `", size = 6 },
]
`
	got, err := Wheels([]byte(lock))
	if err != nil || len(got) != 3 || got[0].Size != 3 || got[1].Size != 5 || got[2].Size != 6 {
		t.Fatalf("%+v %v", got, err)
	}
	if _, err := Wheels([]byte(strings.Replace(lock, "w-3-py3-none-win_amd64", "w-3-py3-none-linux", 1))); err == nil || !strings.Contains(err.Error(), "готового пакета") {
		t.Fatal(err)
	}
}

// A person is sent to «Встановлення» only for what it really brings.
func TestTheHintNamesOnlyOfferedParts(t *testing.T) {
	for _, dir := range BaseAdapters {
		if err := runner.MissingPart(dir); !strings.Contains(err.Error(), "«Встановлення»") {
			t.Errorf("%s: %v", dir, err)
		}
	}
}
