package toolchain

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// ModelEntry describes one verified weight file in config/models_manifest.json.
type ModelEntry struct {
	ID        string `json:"id"`
	Path      string `json:"path"`
	SizeBytes int64  `json:"size_bytes"`
	SHA256    string `json:"sha256"`
	License   string `json:"license"`
	Source    string `json:"source"`
	Required  bool   `json:"required"`
}

// ModelManifest is the top-level manifest schema for local model weights.
type ModelManifest struct {
	SchemaVersion int          `json:"schema_version"`
	Models        []ModelEntry `json:"models"`
}

// ModelCheckStatus summarizes verification of one manifest entry.
type ModelCheckStatus struct {
	ID      string `json:"id"`
	Path    string `json:"path"`
	Status  string `json:"status"` // OK | SKIP | FAIL
	License string `json:"license"`
	Detail  string `json:"detail"`
}

// LoadModelManifest reads config/models_manifest.json under root.
func LoadModelManifest(root string) (ModelManifest, error) {
	p := filepath.Join(root, "config", "models_manifest.json")
	raw, err := os.ReadFile(p)
	if err != nil {
		return ModelManifest{}, err
	}
	var m ModelManifest
	if err := json.Unmarshal(raw, &m); err != nil {
		return ModelManifest{}, fmt.Errorf("models_manifest.json: %w", err)
	}
	return m, nil
}

// VerifyModels checks file existence, size, and SHA-256 against config/models_manifest.json.
func VerifyModels(root string) ([]ModelCheckStatus, error) {
	manifest, err := LoadModelManifest(root)
	if err != nil {
		return nil, err
	}
	baseAbs, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	out := make([]ModelCheckStatus, 0, len(manifest.Models))
	for _, entry := range manifest.Models {
		st := ModelCheckStatus{ID: entry.ID, Path: entry.Path, License: entry.License}
		target := filepath.Join(baseAbs, filepath.FromSlash(entry.Path))
		rel, rErr := filepath.Rel(baseAbs, target)
		if rErr != nil || strings.HasPrefix(rel, "..") {
			st.Status, st.Detail = "FAIL", "шлях поза коренем проєкту"
			out = append(out, st)
			continue
		}
		info, sErr := os.Lstat(target)
		if sErr != nil || info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
			if entry.Required {
				st.Status, st.Detail = "FAIL", "файл моделі відсутній"
			} else {
				st.Status, st.Detail = "SKIP", "не завантажено"
			}
			out = append(out, st)
			continue
		}
		if entry.SizeBytes > 0 && info.Size() != entry.SizeBytes {
			st.Status, st.Detail = "FAIL", fmt.Sprintf("невірний розмір (%d != %d)", info.Size(), entry.SizeBytes)
			out = append(out, st)
			continue
		}
		if entry.SHA256 != "" {
			got, hErr := fileSHA256(target)
			if hErr != nil {
				st.Status, st.Detail = "FAIL", hErr.Error()
				out = append(out, st)
				continue
			}
			if !strings.EqualFold(got, strings.TrimSpace(entry.SHA256)) {
				st.Status, st.Detail = "FAIL", "не збігається SHA-256"
				out = append(out, st)
				continue
			}
		}
		st.Status, st.Detail = "OK", entry.License
		out = append(out, st)
	}
	return out, nil
}

func fileSHA256(path string) (string, error) {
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
