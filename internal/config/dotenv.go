package config

import (
	"bufio"
	"fmt"
	"io"
	"strings"
)

// ParseDotenv parses KEY=VALUE pairs from a .env stream.
// Supports blank lines, # comments, optional "export " prefix, and single/double quotes.
func ParseDotenv(r io.Reader) (map[string]string, error) {
	result := make(map[string]string)
	scanner := bufio.NewScanner(r)
	lineNum := 0

	for scanner.Scan() {
		lineNum++
		line := strings.TrimSpace(scanner.Text())
		// Strip UTF-8 BOM if present on the first line.
		if lineNum == 1 {
			line = strings.TrimPrefix(line, "\uFEFF")
			line = strings.TrimSpace(line)
		}
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}

		if strings.HasPrefix(line, "export ") || strings.HasPrefix(line, "export\t") {
			line = strings.TrimSpace(strings.TrimPrefix(line, "export"))
		}

		idx := strings.IndexByte(line, '=')
		if idx <= 0 {
			return nil, fmt.Errorf("рядок %d: некоректний синтаксис (очікується KEY=VALUE)", lineNum)
		}

		key := strings.TrimSpace(line[:idx])
		if key == "" || strings.ContainsAny(key, " \t") {
			return nil, fmt.Errorf("рядок %d: некоректне ім'я змінної %q", lineNum, key)
		}

		rawVal := strings.TrimSpace(line[idx+1:])
		val, err := parseValue(rawVal, lineNum)
		if err != nil {
			return nil, err
		}
		result[key] = val
	}

	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("помилка читання потоку .env: %w", err)
	}
	return result, nil
}

func parseValue(raw string, lineNum int) (string, error) {
	if raw == "" {
		return "", nil
	}

	quote := raw[0]
	if quote == '"' || quote == '\'' {
		var b strings.Builder
		escaped := false
		closed := false
		rest := ""
		for i := 1; i < len(raw); i++ {
			ch := raw[i]
			if quote == '"' && !escaped && ch == '\\' {
				escaped = true
				continue
			}
			if escaped {
				switch ch {
				case 'n':
					b.WriteByte('\n')
				case 'r':
					b.WriteByte('\r')
				case 't':
					b.WriteByte('\t')
				default:
					b.WriteByte(ch)
				}
				escaped = false
				continue
			}
			if ch == quote {
				closed = true
				rest = strings.TrimSpace(raw[i+1:])
				break
			}
			b.WriteByte(ch)
		}
		if !closed {
			return "", fmt.Errorf("рядок %d: незакриті лапки у значенні", lineNum)
		}
		if rest != "" && !strings.HasPrefix(rest, "#") {
			return "", fmt.Errorf("рядок %d: зайві символи після закриття лапок", lineNum)
		}
		return b.String(), nil
	}

	if commentIdx := strings.Index(raw, " #"); commentIdx >= 0 {
		raw = raw[:commentIdx]
	}
	return strings.TrimSpace(raw), nil
}
