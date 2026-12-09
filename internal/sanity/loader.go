package sanity

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// LoadDir loads blacklist/*.json and sanity/{stopwords,refusals}_*.txt from configDir.
func LoadDir(configDir string) (*Gate, error) {
	g := &Gate{
		stopwords:  make(map[string]map[string]struct{}),
		refusals:   make(map[string][]string),
		blacklists: make(map[string][]blacklistEntry),
	}

	if err := g.loadBlacklists(filepath.Join(configDir, "blacklist")); err != nil {
		return nil, err
	}
	if err := g.loadWordlists(filepath.Join(configDir, "sanity")); err != nil {
		return nil, err
	}
	return g, nil
}

func (g *Gate) loadBlacklists(dir string) error {
	matches, err := filepath.Glob(filepath.Join(dir, "*.json"))
	if err != nil {
		return fmt.Errorf("пошук blacklist/*.json: %w", err)
	}
	sort.Strings(matches)
	for _, path := range matches {
		lang := NormalizeLang(strings.TrimSuffix(filepath.Base(path), ".json"))
		raw, rErr := os.ReadFile(path)
		if rErr != nil {
			return fmt.Errorf("читання %s: %w", path, rErr)
		}
		var doc struct {
			Replacements map[string]string `json:"replacements"`
		}
		if jErr := json.Unmarshal(raw, &doc); jErr != nil {
			return fmt.Errorf("розбір %s: %w", path, jErr)
		}
		entries := make([]blacklistEntry, 0, len(doc.Replacements))
		for k, v := range doc.Replacements {
			trig := strings.ToLower(strings.TrimSpace(k))
			rep := strings.TrimSpace(v)
			if trig != "" && rep != "" {
				entries = append(entries, blacklistEntry{trigger: trig, replacement: rep})
			}
		}
		sort.Slice(entries, func(i, j int) bool {
			return len(entries[i].trigger) > len(entries[j].trigger)
		})
		g.blacklists[lang] = entries
	}
	return nil
}

func (g *Gate) loadWordlists(dir string) error {
	stopFiles, err := filepath.Glob(filepath.Join(dir, "stopwords_*.txt"))
	if err != nil {
		return fmt.Errorf("пошук stopwords_*.txt: %w", err)
	}
	for _, path := range stopFiles {
		base := filepath.Base(path)
		lang := NormalizeLang(strings.TrimSuffix(strings.TrimPrefix(base, "stopwords_"), ".txt"))
		lines, rErr := readWordLines(path)
		if rErr != nil {
			return rErr
		}
		set := make(map[string]struct{}, len(lines))
		for _, w := range lines {
			set[w] = struct{}{}
		}
		g.stopwords[lang] = set
	}

	refFiles, err := filepath.Glob(filepath.Join(dir, "refusals_*.txt"))
	if err != nil {
		return fmt.Errorf("пошук refusals_*.txt: %w", err)
	}
	for _, path := range refFiles {
		base := filepath.Base(path)
		lang := NormalizeLang(strings.TrimSuffix(strings.TrimPrefix(base, "refusals_"), ".txt"))
		lines, rErr := readWordLines(path)
		if rErr != nil {
			return rErr
		}
		g.refusals[lang] = lines
	}
	return nil
}

func readWordLines(path string) ([]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("відкриття %s: %w", path, err)
	}
	defer f.Close()

	var out []string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.ToLower(strings.TrimSpace(sc.Text()))
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		out = append(out, line)
	}
	return out, sc.Err()
}
