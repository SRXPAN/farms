package llm

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"farms/internal/models"
)

// Cache manages atomic disk storage for expensive transcripts and Sanity-validated LLM outputs.
type Cache struct {
	RootDir string
}

// NewCache creates a Cache rooted at rootDir (typically data/cache).
func NewCache(rootDir string) *Cache {
	return &Cache{RootDir: rootDir}
}

// CacheKey computes a deterministic key combining prompt template SHA-256 and rendered input.
func CacheKey(prompt LoadedPrompt, baseRendered string) string {
	sum := sha256.Sum256([]byte(prompt.SHA256 + "\n" + baseRendered))
	h := hex.EncodeToString(sum[:])[:24]
	prefix := prompt.ID
	if len(prefix) > 39 {
		prefix = prefix[:39]
	}
	return prefix + "_" + h
}

// WriteAtomic writes data to destPath via a .part file + Sync + Rename.
func WriteAtomic(destPath string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(destPath), 0o755); err != nil {
		return fmt.Errorf("створення директорії кешу %s: %w", destPath, err)
	}
	partPath := destPath + ".part"
	f, err := os.OpenFile(partPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return fmt.Errorf("відкриття тимчасового файлу кешу %s: %w", partPath, err)
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		_ = os.Remove(partPath)
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		_ = os.Remove(partPath)
		return err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(partPath)
		return err
	}
	return os.Rename(partPath, destPath)
}

// LoadTranscript reads data/cache/{source_id}/transcript.json, decodes into dst, and verifies via validate.
func (c *Cache) LoadTranscript(sourceID string, dst any, validate func() error) (bool, error) {
	if c == nil || !models.IsValidSafeID(sourceID) {
		return false, nil
	}
	path := filepath.Join(c.RootDir, sourceID, "transcript.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return false, nil
		}
		return false, err
	}
	if err := json.Unmarshal(raw, dst); err != nil {
		return false, nil
	}
	if validate != nil {
		if err := validate(); err != nil {
			return false, nil
		}
	}
	return true, nil
}

// SaveTranscript atomically writes data/cache/{source_id}/transcript.json.
func (c *Cache) SaveTranscript(sourceID string, data []byte) error {
	if c == nil {
		return nil
	}
	if !models.IsValidSafeID(sourceID) {
		return fmt.Errorf("некоректний source_id %q для кешу", sourceID)
	}
	return WriteAtomic(filepath.Join(c.RootDir, sourceID, "transcript.json"), data)
}

// LoadLLM reads a cached LLM response from data/cache/{source_id}/llm/{key}.json.
func (c *Cache) LoadLLM(sourceID, key string) ([]byte, bool) {
	if c == nil || !models.IsValidSafeID(sourceID) || !models.IsValidSafeID(key) {
		return nil, false
	}
	raw, err := os.ReadFile(filepath.Join(c.RootDir, sourceID, "llm", key+".json"))
	if err != nil || len(raw) == 0 {
		return nil, false
	}
	return raw, true
}

// SaveLLM atomically persists a Sanity-validated LLM response into data/cache/{source_id}/llm/{key}.json.
func (c *Cache) SaveLLM(sourceID, key string, rawJSON []byte) error {
	if c == nil {
		return nil
	}
	if !models.IsValidSafeID(sourceID) || !models.IsValidSafeID(key) {
		return fmt.Errorf("некоректні ключі кешу (%q, %q)", sourceID, key)
	}
	return WriteAtomic(filepath.Join(c.RootDir, sourceID, "llm", key+".json"), rawJSON)
}
