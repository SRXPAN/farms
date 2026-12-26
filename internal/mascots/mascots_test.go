package mascots

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

var repo = filepath.Join("..", "..")

func TestEveryPackHasAllLayers(t *testing.T) {
	all := List(repo)
	if len(all) < 3 {
		t.Fatalf("built-in characters: %+v", all)
	}
	layers := []string{"head", "preview", "body_idle", "body_point", "body_wave", "body_cheer", "eyes_open", "eyes_closed", "eyes_happy", "eyes_wide"}
	for _, m := range "XABCDEF" {
		layers = append(layers, "mouth_"+string(m))
	}
	for _, m := range all {
		if m.Name == "" || m.Host == "" {
			t.Errorf("%s has no name or personality", m.ID)
		}
		for _, l := range layers {
			if st, err := os.Stat(filepath.Join(dir(repo), m.ID, l+".png")); err != nil || st.Size() == 0 {
				t.Errorf("%s: layer %s: %v", m.ID, l, err)
			}
		}
	}
}

func TestAutoGivesEveryBrandItsOwnLook(t *testing.T) {
	seen := map[string]int{}
	for order := range 21 {
		c, ok := Resolve(repo, Auto, 0, order)
		if !ok {
			t.Fatal("auto found no character")
		}
		look := fmt.Sprint(c.ID, c.Hue)
		if first, dup := seen[look]; dup {
			t.Fatalf("brands %d and %d look the same: %s", first, order, look)
		}
		seen[look] = order
	}
}

func TestResolveRejectsForeignPathsAndMissingFiles(t *testing.T) {
	root := t.TempDir()
	folder := filepath.Join(root, "data", "assets", "mascots")
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(folder, "me.png"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if c, ok := Resolve(root, "file:me.png", 20, 5); !ok || c.Hue != 20 || filepath.Base(c.Path) != "me.png" {
		t.Fatalf("own image: %+v %v", c, ok)
	}
	for _, bad := range []string{"", "file:gone.png", "file:../../.env", "file:a.exe", "../neko", "nobody", Auto} {
		if _, ok := Resolve(root, bad, 0, 0); ok {
			t.Errorf("%q must not resolve", bad)
		}
	}
	for value, want := range map[string]bool{"": true, "auto": true, "neko": true, "file:me.png": true, "file:../x.png": false, "a/b": false} {
		if Valid(value) != want {
			t.Errorf("Valid(%q) != %v", value, want)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "data", "assets", ".disabled.json"), []byte(`{"mascots/me.png":true}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, ok := Resolve(root, "file:me.png", 0, 0); ok {
		t.Error("a switched-off image must not appear")
	}
}
