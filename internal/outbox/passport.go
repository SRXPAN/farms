package outbox

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"path/filepath"

	"farms/internal/db"
)

// WritePassport stores passport.json in an exported package (OSS #7). Shot hashes are taken from
// the files now, so the package proves which bytes were used even after temp/ is cleaned.
// A missing shot file is marked, never invented.
func WritePassport(ctx context.Context, store *db.Store, rootDir, pkgDir, variantID string) error {
	p, err := store.BuildVideoPassport(ctx, variantID)
	if err != nil {
		return err
	}
	for i := range p.Shots {
		path := p.Shots[i].FilePath
		if path == "" {
			continue
		}
		if !filepath.IsAbs(path) {
			path = filepath.Join(rootDir, path)
		}
		if sum, err := fileSHA256(path); err == nil {
			p.Shots[i].SHA256 = sum
		} else {
			p.Shots[i].Missing = true
		}
	}
	raw, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return err
	}
	return writeBytesAtomic(filepath.Join(pkgDir, "passport.json"), append(raw, '\n'))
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
