package audioassets

import (
	"os"
	"path/filepath"
	"testing"
)

func TestChooseOverlayOptionalAndDeterministic(t *testing.T) {
	root := t.TempDir()
	if _, ok := ChooseOverlay(root, "var_1"); ok {
		t.Fatal("expected ok=false when data/assets/overlays does not exist")
	}

	dir := filepath.Join(root, "data", "assets", "overlays")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, ok := ChooseOverlay(root, "var_1"); ok {
		t.Fatal("expected ok=false when data/assets/overlays is empty")
	}

	// Non-image or empty files must be ignored.
	if err := os.WriteFile(filepath.Join(dir, "ignore.txt"), []byte("nope"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "empty.png"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, ok := ChooseOverlay(root, "var_1"); ok {
		t.Fatal("expected ok=false when only ineligible files exist")
	}

	p := filepath.Join(dir, "sticker.png")
	if err := os.WriteFile(p, []byte("fake-png-overlay"), 0o600); err != nil {
		t.Fatal(err)
	}
	u1, ok1 := ChooseOverlay(root, "var_1")
	u2, ok2 := ChooseOverlay(root, "var_1")
	if !ok1 || !ok2 || u1.Kind != "overlays" || u1.Path != p || len(u1.SHA256) != 64 || u1.SHA256 != u2.SHA256 {
		t.Fatalf("unexpected ChooseOverlay result: u1=%+v u2=%+v ok=%v/%v", u1, u2, ok1, ok2)
	}
}
