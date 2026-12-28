package toolchain

import (
	"os"
	"path/filepath"
	"testing"
)

func TestProgramLooksInTheToolsFolder(t *testing.T) {
	root := t.TempDir()
	put := func(parts ...string) string {
		file := filepath.Join(append([]string{root}, parts...)...)
		if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte("x"), 0o700); err != nil {
			t.Fatal(err)
		}
		return file
	}
	box, own := put("tools", "sing-box", "sing-box.exe"), put("mine", "adb.exe")
	layout := Resolve(root)
	for _, c := range []struct{ name, override, want string }{
		{"sing-box.exe", "", box},
		{"adb", own, own},
		{"adb", filepath.Join("mine", "adb.exe"), own}, // relative to the farm, not to the folder the core was started from
		{"adb", filepath.Join("mine", "none.exe"), ""},
		{"adb", filepath.Join(root, "mine"), ""},
	} {
		if got := layout.Program(c.name, c.override); got != c.want {
			t.Errorf("%s %q: %q, треба %q", c.name, c.override, got, c.want)
		}
	}
}
