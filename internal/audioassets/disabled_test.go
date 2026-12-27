package audioassets

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// A file switched off in the studio never enters a new render, and a video already mixed with it
// is stopped before delivery, like a revoked grant.
func TestDisabledAssetsStayOutOfRenders(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "data", "assets")
	for _, kind := range []string{"music", "memes"} {
		if err := os.MkdirAll(filepath.Join(dir, kind), 0700); err != nil {
			t.Fatal(err)
		}
	}
	write := func(file, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, file), []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("music/song.wav", "fixture")
	write("memes/cat.mp4", "clip")
	write("rights.json", fmt.Sprintf(`[{"file":"music/song.wav","sha256":"%x","commercial_sync_and_distribution":true}]`,
		sha256.Sum256([]byte("fixture"))))
	uses, err := Choose(root, "v", []string{"music"})
	if err != nil || len(uses) != 1 {
		t.Fatal(uses, err)
	}
	manifest, _ := json.Marshal(map[string]any{"audio_assets": uses})
	if _, ok := ChooseMeme(root, "v"); !ok {
		t.Fatal("meme expected before switching off")
	}
	write(".disabled.json", `{"music/song.wav": true, "memes/cat.mp4": true}`)
	if uses, err := Choose(root, "v", []string{"music"}); err != nil || len(uses) != 0 {
		t.Fatal("disabled music chosen", uses, err)
	}
	if err := Check(root, string(manifest), "youtube"); err == nil {
		t.Fatal("a video mixed with a disabled file must not be delivered")
	}
	if _, ok := ChooseMeme(root, "v"); ok {
		t.Fatal("disabled meme chosen")
	}
	write(".disabled.json", `{}`)
	if err := Check(root, string(manifest), "youtube"); err != nil {
		t.Fatal(err)
	}
}
