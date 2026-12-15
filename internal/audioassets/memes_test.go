package audioassets

import (
	"os"
	"path/filepath"
	"testing"
)

func TestChooseMemeOptionalAndDeterministic(t *testing.T) {
	root := t.TempDir()
	// Empty/missing folder must return false without errors.
	if _, ok := ChooseMeme(root, "var_1"); ok {
		t.Fatal("expected ok=false when data/assets/memes does not exist")
	}

	dir := filepath.Join(root, "data", "assets", "memes")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, ok := ChooseMeme(root, "var_1"); ok {
		t.Fatal("expected ok=false when data/assets/memes is empty")
	}

	p := filepath.Join(dir, "reaction.mp4")
	if err := os.WriteFile(p, []byte("fake-mp4-meme"), 0o600); err != nil {
		t.Fatal(err)
	}
	u1, ok1 := ChooseMeme(root, "var_1")
	u2, ok2 := ChooseMeme(root, "var_1")
	if !ok1 || !ok2 || u1.Kind != "memes" || u1.Path != p || len(u1.SHA256) != 64 || u1.SHA256 != u2.SHA256 {
		t.Fatalf("unexpected ChooseMeme result: u1=%+v u2=%+v ok=%v/%v", u1, u2, ok1, ok2)
	}
}
