package audioassets

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Inventory counts what the renderer could use right now. Granted tracks are counted after the same
// SHA-256 verification as Choose, so the number on screen is the number the renderer accepts.
type Inventory struct {
	Music    int    `json:"music"`
	SFX      int    `json:"sfx"`
	Memes    int    `json:"memes"`
	Overlays int    `json:"overlays"`
	Problem  string `json:"problem,omitempty"`
}

// Count returns the usable assets of data/assets.
func Count(root string) Inventory {
	var inv Inventory
	entries, err := catalog(root)
	if err != nil {
		inv.Problem = err.Error()
	}
	for _, e := range entries {
		for _, kind := range []string{"music", "sfx"} {
			if !e.approved(kind) {
				continue
			}
			if _, ok := e.verify(root, kind); ok && kind == "music" {
				inv.Music++
			} else if ok {
				inv.SFX++
			}
		}
	}
	inv.Memes = countFiles(filepath.Join(root, "data", "assets", "memes"), maxMemeBytes, ".mp4", ".mov", ".webm")
	inv.Overlays = countFiles(filepath.Join(root, "data", "assets", "overlays"), maxOverlayBytes, ".png", ".jpg", ".jpeg", ".webp")
	return inv
}

func countFiles(dir string, limit int64, exts ...string) int {
	st, err := os.Lstat(dir)
	if err != nil || !st.IsDir() || st.Mode()&os.ModeSymlink != 0 {
		return 0
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0
	}
	n := 0
	for _, e := range entries {
		if !slices.Contains(exts, strings.ToLower(filepath.Ext(e.Name()))) {
			continue
		}
		if info, err := e.Info(); err == nil && info.Mode().IsRegular() && info.Size() > 0 && info.Size() <= limit {
			n++
		}
	}
	return n
}
