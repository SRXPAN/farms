package config

import (
	"bytes"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"farms/internal/vault"
)

// quote writes a value so that ParseDotenv returns the same text.
func quote(value string) string {
	plain := value == strings.TrimSpace(value) && !strings.Contains(value, " #") && !strings.HasPrefix(value, "\"") && !strings.HasPrefix(value, "'") && !strings.HasPrefix(value, "#")
	switch {
	case plain:
		return value
	case !strings.Contains(value, "'"):
		return "'" + value + "'"
	default:
		return "\"" + strings.NewReplacer("\\", "\\\\", "\"", "\\\"").Replace(value) + "\""
	}
}

func splitLines(raw []byte) ([]string, string) {
	sep, text := "\n", string(raw)
	if strings.Contains(text, "\r\n") {
		sep, text = "\r\n", strings.ReplaceAll(text, "\r\n", "\n")
	}
	if text = strings.TrimSuffix(text, "\n"); text == "" {
		return nil, sep
	}
	return strings.Split(text, "\n"), sep
}

// lineKey returns the parameter a line sets and whether the line is commented out.
func lineKey(line string) (key string, comment bool) {
	text := strings.TrimSpace(strings.TrimPrefix(line, "\uFEFF"))
	if strings.HasPrefix(text, "#") {
		comment, text = true, strings.TrimSpace(strings.TrimLeft(text, "#"))
	}
	text = strings.TrimSpace(strings.TrimPrefix(text, "export "))
	name, _, ok := strings.Cut(text, "=")
	if name = strings.TrimSpace(name); !ok || !paramName.MatchString(name) {
		return "", comment
	}
	return name, comment
}

// editEnv changes the named parameters and keeps every other line, its order, its comments and the line ends. Of several
// lines with one name all are changed, otherwise an old one could come back.
func editEnv(envPath string, changes map[string]string, also ...func([]string) []string) error {
	raw, err := readEnv(envPath)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	lines, sep := splitLines(raw)
	done := map[string]bool{}
	for i, line := range lines {
		key, comment := lineKey(line)
		value, ok := changes[key]
		if !ok || comment {
			continue
		}
		lines[i], done[key] = key+"="+quote(value), true
	}
	for _, key := range slices.Sorted(maps.Keys(changes)) {
		if value := changes[key]; !done[key] && value != "" {
			lines = append(lines, key+"="+quote(value))
		}
	}
	for _, change := range also {
		lines = change(lines)
	}
	out := []byte(strings.Join(lines, sep) + sep)
	if bytes.Equal(out, raw) {
		return nil
	}
	if _, err := ParseDotenv(bytes.NewReader(out)); err != nil {
		return err // never replace a readable file with a broken one
	}
	if err := os.MkdirAll(filepath.Dir(envPath), 0o755); err != nil {
		return err
	}
	return vault.WriteAtomic(envPath, out, nil)
}

// A key somebody commented out is still a key in the open. The samples of the template are not.
func blankComments(lines []string) []string {
	for i, line := range lines {
		key, comment := lineKey(line)
		if !comment || !IsSecret(key) {
			continue
		}
		head, value, _ := strings.Cut(line, "=")
		if value = strings.TrimSpace(value); value != "" && !strings.Contains(value, "user:pass@") {
			lines[i] = head + "="
		}
	}
	return lines
}

// cleanBackup erases the secrets that older versions copied into .env.bak: the named ones, or all of them.
func cleanBackup(envPath string, only []string) error {
	path := envPath + ".bak"
	raw, err := readEnv(path)
	if errors.Is(err, os.ErrNotExist) || !vault.Supported {
		return nil
	}
	if err != nil {
		return err
	}
	lines, sep := splitLines(raw)
	for i, line := range lines {
		if key, _ := lineKey(line); IsSecret(key) && (len(only) == 0 || slices.Contains(only, key)) {
			lines[i] = line[:strings.Index(line, "=")+1]
		}
	}
	out := []byte(strings.Join(blankComments(lines), sep) + sep)
	if bytes.Equal(out, raw) {
		return nil
	}
	return vault.WriteAtomic(path, out, nil)
}
