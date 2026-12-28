package doctor

import (
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"path/filepath"
	"strings"

	"farms/internal/config"
)

// ResolveWhisperCpp finds the optional whisper.cpp binary where the adapter
// looks for it: the override, then tools/whisper-cpp.
func ResolveWhisperCpp(root, override string) string {
	candidates := []string{}
	if strings.TrimSpace(override) != "" {
		p := override
		if !filepath.IsAbs(p) {
			p = filepath.Join(root, p)
		}
		candidates = append(candidates, p)
	}
	for _, name := range []string{"whisper-cli.exe", "main.exe", "whisper-cli"} {
		candidates = append(candidates, filepath.Join(root, "tools", "whisper-cpp", name))
	}
	for _, cand := range candidates {
		if st, err := os.Stat(cand); err == nil && !st.IsDir() {
			if abs, aErr := filepath.Abs(cand); aErr == nil {
				return abs
			}
			return cand
		}
	}
	return ""
}

func checkWhisperVulkan(root string, cfg config.Config) Check {
	c := Check{Name: "whisper:vulkan"}
	wc, err := cfg.Whisper()
	if err != nil {
		c.Status, c.Detail = StatusWARN, err.Error()
		return c
	}
	bin := ResolveWhisperCpp(root, wc.Binary)
	model := wc.ModelFile(root)
	if st, err := os.Stat(model); err != nil || st.IsDir() {
		model = ""
	}
	pinned := wc.PinnedModelSHA256(root)
	if model != "" && pinned != "" {
		if got, err := hashFileHex(model); err != nil || got != pinned {
			c.Status = StatusFAIL
			c.Detail = "модель " + filepath.Base(model) + " пошкоджено: її SHA-256 не збігається. Завантажте її знову, поки що мову розпізнає звичайний рушій"
			return c
		}
	}

	if wc.Backend != config.WhisperBackendVulkan && (bin == "" || model == "") {
		c.Status = StatusSKIP
		c.Detail = "вимкнено, мову розпізнає звичайний рушій"
		return c
	}
	if bin == "" || model == "" {
		c.Status = StatusWARN
		c.Detail = "вибрано відеокарту, але програми або моделі немає. Мову розпізнає звичайний рушій"
		return c
	}
	if pinned == "" {
		c.Status = StatusWARN
		c.Detail = "цієї моделі немає в переліку перевірених, тому її не використано. Мову розпізнає звичайний рушій"
		return c
	}
	c.Status = StatusOK
	c.Detail = "програма і модель готові. Якщо відеокарта відмовить, мову розпізнає звичайний рушій"
	return c
}

func hashFileHex(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
