package audioassets

import (
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const maxOverlayBytes = 25 << 20

// ChooseOverlay deterministically picks one optional local overlay image from data/assets/overlays/.
// Returns zero Use and ok=false when the folder does not exist or contains no eligible image files.
func ChooseOverlay(root, variant string) (Use, bool) {
	dir := filepath.Join(root, "data", "assets", "overlays")
	st, err := os.Lstat(dir)
	if err != nil || !st.IsDir() || st.Mode()&os.ModeSymlink != 0 {
		return Use{}, false
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return Use{}, false
	}
	var files []string
	off := Disabled(root)
	for _, e := range entries {
		name := e.Name()
		switch strings.ToLower(filepath.Ext(name)) {
		case ".png", ".jpg", ".jpeg", ".webp":
		default:
			continue
		}
		info, err := e.Info()
		if err != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 || info.Size() <= 0 || info.Size() > maxOverlayBytes {
			continue
		}
		if off["overlays/"+name] {
			continue
		}
		files = append(files, name)
	}
	if len(files) == 0 {
		return Use{}, false
	}
	sort.Strings(files)
	h := sha256.Sum256([]byte(variant + ":overlays"))
	chosen := files[(int(h[0])*256+int(h[1]))%len(files)]
	full := filepath.Join(dir, chosen)
	f, err := os.OpenInRoot(dir, chosen)
	if err != nil {
		return Use{}, false
	}
	defer f.Close()
	stat, err := f.Stat()
	if err != nil || !stat.Mode().IsRegular() || stat.Size() <= 0 || stat.Size() > maxOverlayBytes {
		return Use{}, false
	}
	sum := sha256.New()
	if _, err := io.Copy(sum, f); err != nil {
		return Use{}, false
	}
	return Use{Kind: "overlays", SHA256: fmt.Sprintf("%x", sum.Sum(nil)), Path: full}, true
}
