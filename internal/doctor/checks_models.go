package doctor

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"farms/internal/toolchain"
)

// CheckFastEmbedModels checks optional CPU FastEmbed weights under tools/models/fastembed
// and cross-checks config/models_manifest.json via toolchain.VerifyModels.
// Missing optional weights always report SKIP (never FAIL).
func CheckFastEmbedModels(root string) Check {
	fastEmbedDir := filepath.Join(root, "tools", "models", "fastembed")
	onnxCount := countONNXFiles(fastEmbedDir)

	statuses, err := toolchain.VerifyModels(root)
	if err != nil {
		if onnxCount == 0 {
			return Check{
				Name:     "fastembed_models",
				Status:   StatusSKIP,
				Detail:   "опціональні ваги FastEmbed не завантажено (працює lexical fallback)",
				Required: false,
			}
		}
		return Check{
			Name:     "fastembed_models",
			Status:   StatusOK,
			Detail:   fmt.Sprintf("знайдено %d ONNX-файл(ів) у tools/models/fastembed", onnxCount),
			Required: false,
		}
	}

	var bad []string
	manifestFastEmbed := 0
	manifestOK := 0
	for _, st := range statuses {
		if !strings.HasPrefix(strings.ToLower(st.ID), "fastembed") && !strings.Contains(strings.ToLower(st.Path), "fastembed") {
			continue
		}
		manifestFastEmbed++
		switch st.Status {
		case "OK":
			manifestOK++
		case "FAIL":
			bad = append(bad, fmt.Sprintf("%s: %s", st.ID, st.Detail))
		}
	}

	if len(bad) > 0 {
		return Check{
			Name:     "fastembed_models",
			Status:   StatusWARN,
			Detail:   "проблема з вагами FastEmbed: " + strings.Join(bad, "; "),
			Required: false,
		}
	}
	if manifestFastEmbed > 0 && manifestOK == manifestFastEmbed {
		return Check{
			Name:     "fastembed_models",
			Status:   StatusOK,
			Detail:   fmt.Sprintf("FastEmbed ваги перевірено (%d OK)", manifestOK),
			Required: false,
		}
	}
	if onnxCount > 0 {
		return Check{
			Name:     "fastembed_models",
			Status:   StatusOK,
			Detail:   fmt.Sprintf("знайдено %d ONNX-файл(ів) у tools/models/fastembed", onnxCount),
			Required: false,
		}
	}
	return Check{
		Name:     "fastembed_models",
		Status:   StatusSKIP,
		Detail:   "опціональні ваги FastEmbed не завантажено (працює lexical fallback)",
		Required: false,
	}
}

// CheckModelsManifest converts toolchain.VerifyModels results into doctor Check entries.
// Optional missing entries remain SKIP so doctor never fails without optional downloads.
func CheckModelsManifest(root string) []Check {
	statuses, err := toolchain.VerifyModels(root)
	if err != nil {
		return []Check{{
			Name:     "models_manifest",
			Status:   StatusSKIP,
			Detail:   "config/models_manifest.json недоступний",
			Required: false,
		}}
	}
	out := make([]Check, 0, len(statuses))
	for _, st := range statuses {
		status := StatusSKIP
		switch st.Status {
		case "OK":
			status = StatusOK
		case "FAIL":
			status = StatusFAIL
		}
		out = append(out, Check{
			Name:     "model:" + st.ID,
			Status:   status,
			Detail:   st.Detail,
			Required: false,
		})
	}
	return out
}

func countONNXFiles(dir string) int {
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		return 0
	}
	n := 0
	_ = filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if strings.HasSuffix(strings.ToLower(d.Name()), ".onnx") {
			n++
		}
		return nil
	})
	return n
}
