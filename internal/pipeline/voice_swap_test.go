package pipeline

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"farms/internal/db"
)

func voiceFiles(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.IsDir() {
			out[e.Name()] = "folder"
			continue
		}
		raw, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		out[e.Name()] = string(raw)
	}
	return out
}

// The power goes off after every step of the swap. The next start finds either the old narration whole, or, when the base
// has already switched, the new one whole, and no spare files. A second start changes nothing.
func TestAPowerCutNeverMixesTheVoiceOfTwoVersions(t *testing.T) {
	defer func() { renameFile = os.Rename }()
	old := map[string]string{"narration.wav": "old voice", "words.json": "old words", voiceCheckpointFile: "old note"}
	fresh := map[string]string{"narration.mp3": "new voice", "words.json": "new words", voiceCheckpointFile: "new note"}
	stop := errors.New("no power")
	for steps := 0; steps <= len(old)+len(fresh); steps++ {
		for _, switched := range []bool{false, true} {
			if switched && steps < len(old)+len(fresh) {
				continue // the base switches only after every step
			}
			root := t.TempDir()
			store := openRegressStore(t, root)
			seedBrand(t, store, "brand_a", "uk-UA")
			id := seedReadyVariant(t, store, "https://www.youtube.com/watch?v=voiceswap01", "brand_a", "", regressNow)
			var seen string
			if err := store.Reader().QueryRow("SELECT updated_at FROM variants WHERE id=?", id).Scan(&seen); err != nil {
				t.Fatal(err)
			}
			work := filepath.Join(root, "temp", "src", id)
			from := filepath.Join(work, "rev_1")
			for dir, files := range map[string]map[string]string{work: old, from: fresh} {
				if err := os.MkdirAll(dir, 0o755); err != nil {
					t.Fatal(err)
				}
				for name, text := range files {
					if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
						t.Fatal(err)
					}
				}
			}
			swap, err := PrepareVoice(work, from, id, seen)
			if err != nil {
				t.Fatal(err)
			}
			left := steps
			renameFile = func(a, b string) error {
				if left == 0 {
					return stop
				}
				left--
				return os.Rename(a, b)
			}
			if err := swap.Apply(); steps < len(old)+len(fresh) && !errors.Is(err, stop) {
				t.Fatal(steps, err)
			}
			want := map[string]string{}
			for name, text := range old {
				want[name] = text
			}
			if switched {
				if _, err := store.Writer().Exec("UPDATE variants SET updated_at=? WHERE id=?", db.FormatTime(regressNow.AddDate(1, 0, 0)), id); err != nil {
					t.Fatal(err)
				}
				want = map[string]string{"rev_1": "folder"}
				for name, text := range fresh {
					want[name] = text
				}
			}
			for start := range 2 {
				if err := RecoverVoice(t.Context(), store, root); err != nil {
					t.Fatal(err)
				}
				got := voiceFiles(t, work)
				if len(got) != len(want) {
					t.Errorf("step %d, switched %v, start %d: %v", steps, switched, start, got)
				}
				for name, text := range want {
					if got[name] != text {
						t.Errorf("step %d, switched %v, start %d: %s is %q", steps, switched, start, name, got[name])
					}
				}
			}
			if _, err := os.Stat(filepath.Join(work, voiceSwapFile)); !errors.Is(err, fs.ErrNotExist) {
				t.Error("the note of the swap is left", err)
			}
		}
	}
}
