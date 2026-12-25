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
// A missing shot file is marked, never invented. Local filesystem paths and signed URL parameters
// are scrubbed before serialization.
func WritePassport(ctx context.Context, store *db.Store, rootDir, pkgDir, variantID string) error {
	p, err := store.BuildVideoPassport(ctx, variantID)
	if err != nil {
		return err
	}
	for i := range p.Shots {
		path := p.Shots[i].FilePath
		if path != "" {
			if !filepath.IsAbs(path) {
				path = filepath.Join(rootDir, path)
			}
			if sum, err := fileSHA256(path); err == nil {
				p.Shots[i].SHA256 = sum
			} else {
				p.Shots[i].Missing = true
			}
		}
		p.Shots[i].FilePath = ""
		p.Shots[i].SourceURL = db.SanitizeSourceURL(p.Shots[i].SourceURL)
	}
	sanitizePassportForExport(&p)
	raw, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return err
	}
	return writeBytesAtomic(filepath.Join(pkgDir, "passport.json"), append(raw, '\n'))
}

func sanitizePassportForExport(p *db.VideoPassport) {
	cleanedSources := make([]string, 0, len(p.FactSources))
	for _, u := range p.FactSources {
		if clean := db.SanitizeSourceURL(u); clean != "" {
			cleanedSources = append(cleanedSources, clean)
		}
	}
	p.FactSources = cleanedSources
	for i := range p.FactDetails {
		p.FactDetails[i].SourceURL = db.SanitizeSourceURL(p.FactDetails[i].SourceURL)
	}
	scrubPassportMaps(p.Audio)
	scrubPassportMaps(p.QCChecks)
}

func scrubPassportMaps(items []map[string]any) {
	for _, m := range items {
		if m == nil {
			continue
		}
		for _, k := range []string{"file_path", "abs_path", "local_path", "path"} {
			delete(m, k)
		}
		for _, k := range []string{"url", "source_url"} {
			if raw, ok := m[k].(string); ok {
				m[k] = db.SanitizeSourceURL(raw)
			}
		}
	}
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
