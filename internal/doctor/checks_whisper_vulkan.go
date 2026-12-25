package doctor

import (
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"path/filepath"
	"strings"

	"farms/internal/config"
	"farms/internal/toolchain"
)

// ResolveWhisperCpp finds the optional whisper.cpp binary under override, tools/whisper-cpp, or PATH.
func ResolveWhisperCpp(root, override string) string {
	candidates := []string{}
	if strings.TrimSpace(override) != "" {
		p := override
		if !filepath.IsAbs(p) && strings.ContainsAny(p, `/\`) {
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
	layout := toolchain.Resolve(root)
	for _, name := range []string{"whisper-cli", "whisper-cpp"} {
		if p, _, err := layout.LookPath(name); err == nil {
			return p
		}
	}
	return ""
}

// ResolveWhisperModel finds the optional GGML whisper model path.
func ResolveWhisperModel(root, override string) string {
	if strings.TrimSpace(override) != "" {
		p := override
		if !filepath.IsAbs(p) {
			p = filepath.Join(root, p)
		}
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			if abs, aErr := filepath.Abs(p); aErr == nil {
				return abs
			}
			return p
		}
		return ""
	}
	def := filepath.Join(root, "tools", "models", "whisper", "ggml-small.bin")
	if st, err := os.Stat(def); err == nil && !st.IsDir() {
		return def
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
	model := ResolveWhisperModel(root, wc.ModelPath)

	// Verify SHA-256 whenever a manifest entry matches the model file on disk.
	if model != "" {
		if manifest, mErr := toolchain.LoadModelManifest(root); mErr == nil {
			for _, entry := range manifest.Models {
				target := filepath.Join(root, filepath.FromSlash(entry.Path))
				if filepath.Clean(target) != filepath.Clean(model) || entry.SHA256 == "" {
					continue
				}
				if got, hErr := hashFileHex(model); hErr != nil || !strings.EqualFold(got, entry.SHA256) {
					c.Status = StatusFAIL
					c.Detail = "не збігається SHA-256 для моделі whisper.cpp: " + filepath.Base(model)
					return c
				}
			}
		}
	}

	if wc.Backend != config.WhisperBackendVulkan && (bin == "" || model == "") {
		c.Status = StatusSKIP
		c.Detail = "опціонально (дефолт: faster-whisper cpu/int8); встановлення: scripts/install_whisper_vulkan.ps1"
		return c
	}
	if bin == "" || model == "" {
		c.Status = StatusWARN
		c.Detail = "WHISPER_BACKEND=whisper_cpp_vulkan, але бінарник або модель відсутні; працює резерв faster-whisper cpu/int8"
		return c
	}
	c.Status = StatusOK
	c.Detail = "whisper.cpp Vulkan готовий (під GPU_LOCK, резерв cpu/int8)"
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
