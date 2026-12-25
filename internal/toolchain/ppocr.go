package toolchain

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
)

// CheckPPOCR verifies the same pinned bytes as the loader in footage_scout.
// This optional CPU network is never downloaded during startup or diagnosis.
func CheckPPOCR(root string) error {
	var spec struct {
		Model string `json:"model"`
		SHA   string `json:"sha256"`
		Size  int64  `json:"size_bytes"`
	}
	raw, err := os.ReadFile(filepath.Join(root, "config", "ppocr.json"))
	if err != nil {
		return err
	}
	if err = json.Unmarshal(raw, &spec); err != nil || !filepath.IsLocal(spec.Model) || filepath.Base(spec.Model) != spec.Model ||
		filepath.Ext(spec.Model) != ".onnx" || spec.Size <= 0 || spec.Size > 16<<20 {
		return errors.New("некоректний опис PP-OCR")
	}
	path := filepath.Join(root, "tools", "models", "opencv", spec.Model)
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Size() != spec.Size {
		return errors.New("некоректний файл PP-OCR")
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	hash := sha256.New()
	n, err := io.Copy(hash, io.LimitReader(f, spec.Size+1))
	if err != nil {
		return err
	}
	if n != spec.Size || hex.EncodeToString(hash.Sum(nil)) != spec.SHA {
		return errors.New("невірний SHA-256 PP-OCR")
	}
	return nil
}
