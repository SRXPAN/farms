// Package llm provides a strict placeholder prompt renderer, rate-limit-aware OpenAI/Ollama JSON client, and Sanity-gated disk caching.
package llm

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"farms/internal/models"
)

var validPlaceholderName = regexp.MustCompile(`^[a-z0-9_]+$`)

// LoadedPrompt represents a parsed prompt template file and its required placeholder set.
type LoadedPrompt struct {
	ID           string
	Raw          string
	SHA256       string
	Placeholders []string
}

// LoadPrompt reads <promptsDir>/<promptID>.md, parses all {{placeholder}} tokens, and computes its SHA-256 hash.
func LoadPrompt(promptsDir, promptID string) (LoadedPrompt, error) {
	if !models.IsValidSafeID(promptID) {
		return LoadedPrompt{}, fmt.Errorf("некоректний prompt_id %q", promptID)
	}
	path := filepath.Join(promptsDir, promptID+".md")
	rawBytes, err := os.ReadFile(path)
	if err != nil {
		return LoadedPrompt{}, fmt.Errorf("читання промпта %s: %w", path, err)
	}
	raw := string(rawBytes)
	placeholders, err := parsePlaceholders(raw)
	if err != nil {
		return LoadedPrompt{}, fmt.Errorf("промпт %s: %w", path, err)
	}
	sum := sha256.Sum256(rawBytes)
	return LoadedPrompt{
		ID:           promptID,
		Raw:          raw,
		SHA256:       hex.EncodeToString(sum[:]),
		Placeholders: placeholders,
	}, nil
}

func parsePlaceholders(raw string) ([]string, error) {
	seen := make(map[string]bool)
	var names []string

	pos := 0
	for {
		rel := strings.Index(raw[pos:], "{{")
		if rel < 0 {
			break
		}
		start := pos + rel
		closeRel := strings.Index(raw[start+2:], "}}")
		if closeRel < 0 {
			return nil, fmt.Errorf("незакритий маркер {{ на позиції %d", start)
		}
		name := raw[start+2 : start+2+closeRel]
		if !validPlaceholderName.MatchString(name) {
			return nil, fmt.Errorf("некоректна назва плейсхолдера %q (очікується ^[a-z0-9_]+$)", name)
		}
		if !seen[name] {
			seen[name] = true
			names = append(names, name)
		}
		pos = start + 2 + closeRel + 2
	}
	sort.Strings(names)
	return names, nil
}

// Render substitutes all declared {{placeholder}} tokens in a single non-recursive pass.
// Missing required placeholders or unexpected extra keys return an error.
func (p LoadedPrompt) Render(vars map[string]string) (string, error) {
	expected := make(map[string]struct{}, len(p.Placeholders))
	for _, name := range p.Placeholders {
		if _, ok := vars[name]; !ok {
			return "", fmt.Errorf("промпт %s: відсутній плейсхолдер {{%s}}", p.ID, name)
		}
		expected[name] = struct{}{}
	}
	for k := range vars {
		if _, ok := expected[k]; !ok {
			return "", fmt.Errorf("промпт %s: невідомий плейсхолдер %q", p.ID, k)
		}
	}

	var b strings.Builder
	b.Grow(len(p.Raw))
	pos := 0
	for {
		rel := strings.Index(p.Raw[pos:], "{{")
		if rel < 0 {
			b.WriteString(p.Raw[pos:])
			break
		}
		start := pos + rel
		b.WriteString(p.Raw[pos:start])
		closeRel := strings.Index(p.Raw[start+2:], "}}")
		name := p.Raw[start+2 : start+2+closeRel]
		b.WriteString(vars[name])
		pos = start + 2 + closeRel + 2
	}
	return b.String(), nil
}
