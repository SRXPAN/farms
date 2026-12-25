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

const maxMemeBytes = 100 << 20

// ChooseMeme deterministically picks one optional local green-screen meme from data/assets/memes/.
// Returns zero Use and ok=false when the folder does not exist or contains no eligible video files.
func ChooseMeme(root, variant string) (Use, bool) {
	dir := filepath.Join(root, "data", "assets", "memes")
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
		ext := strings.ToLower(filepath.Ext(name))
		if ext != ".mp4" && ext != ".mov" && ext != ".webm" {
			continue
		}
		info, err := e.Info()
		if err != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 || info.Size() <= 0 || info.Size() > maxMemeBytes {
			continue
		}
		if off["memes/"+name] {
			continue
		}
		files = append(files, name)
	}
	if len(files) == 0 {
		return Use{}, false
	}
	sort.Strings(files)
	h := sha256.Sum256([]byte(variant + ":memes"))
	chosen := files[(int(h[0])*256+int(h[1]))%len(files)]
	full := filepath.Join(dir, chosen)
	f, err := os.OpenInRoot(dir, chosen)
	if err != nil {
		return Use{}, false
	}
	defer f.Close()
	sum := sha256.New()
	if _, err := io.Copy(sum, f); err != nil {
		return Use{}, false
	}
	return Use{Kind: "memes", SHA256: fmt.Sprintf("%x", sum.Sum(nil)), Path: full}, true
}
