// Package runner executes isolated external adapters inside OS process trees
// with watchdogs, 16 MB JSONL streaming, secret guards, and batch isolation.
package runner

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"farms/internal/models"
)

var validAdapterName = regexp.MustCompile(`^[a-z0-9_-]+$`)

// LoadManifest reads and strictly validates an adapter.json manifest file.
func LoadManifest(path string) (models.AdapterManifest, error) {
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return models.AdapterManifest{}, fmt.Errorf("%w (%s)", MissingPart(filepath.Dir(path)), filepath.Base(path))
	}
	if err != nil {
		return models.AdapterManifest{}, fmt.Errorf("читання маніфесту %s: %w", path, err)
	}

	var m models.AdapterManifest
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&m); err != nil {
		return models.AdapterManifest{}, fmt.Errorf("парсинг маніфесту %s: %w", path, err)
	}
	if err := ValidateManifest(m); err != nil {
		return models.AdapterManifest{}, fmt.Errorf("валідація маніфесту %s: %w", path, err)
	}
	return m, nil
}

// ValidateManifest validates all required fields and bounds of an AdapterManifest.
func ValidateManifest(m models.AdapterManifest) error {
	if !validAdapterName.MatchString(m.Name) {
		return fmt.Errorf("некоректне ім'я адаптера %q", m.Name)
	}
	if !slices.Contains(models.AllStages, m.Stage) {
		return fmt.Errorf("некоректний stage %q", m.Stage)
	}
	if !slices.Contains(models.AllRuntimes, m.Runtime) {
		return fmt.Errorf("некоректний runtime %q", m.Runtime)
	}
	if len(m.EntryCommand) == 0 || strings.TrimSpace(m.EntryCommand[0]) == "" {
		return fmt.Errorf("entry_command не може бути порожнім")
	}
	if strings.TrimSpace(m.SchemaVersion) == "" {
		return fmt.Errorf("schema_version обов'язковий")
	}
	if strings.TrimSpace(m.MinToolVersion) == "" {
		return fmt.Errorf("min_tool_version обов'язковий")
	}
	if m.TimeoutSec < 1 {
		return fmt.Errorf("timeout_sec має бути >= 1, отримано %d", m.TimeoutSec)
	}
	if m.IdleTimeoutSec < 1 {
		return fmt.Errorf("idle_timeout_sec має бути >= 1, отримано %d", m.IdleTimeoutSec)
	}
	return nil
}
