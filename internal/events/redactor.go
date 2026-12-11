// Package events provides secret redaction, rotating structured logging,
// and the SQLite-backed PipelineEvent bus.
package events

import (
	"regexp"
	"sort"
	"strings"
)

var urlCredsPattern = regexp.MustCompile(`([a-zA-Z][a-zA-Z0-9+.-]*://)?([^:@/\s]+):([^@/\s]+)@`)

// Redactor masks sensitive credentials in logs, events, and database error messages.
type Redactor struct {
	secrets  []string
	replacer *strings.Replacer
}

// NewRedactor constructs a Redactor from explicit secret strings (>= 4 chars)
// plus automatic URL credential masking.
func NewRedactor(secrets ...string) *Redactor {
	seen := make(map[string]struct{})
	var unique []string
	for _, s := range secrets {
		s = strings.TrimSpace(s)
		if len(s) < 4 {
			continue
		}
		if _, ok := seen[s]; ok {
			continue
		}
		seen[s] = struct{}{}
		unique = append(unique, s)
	}

	sort.Slice(unique, func(i, j int) bool {
		if len(unique[i]) != len(unique[j]) {
			return len(unique[i]) > len(unique[j])
		}
		return unique[i] < unique[j]
	})

	var replacer *strings.Replacer
	if len(unique) > 0 {
		pairs := make([]string, 0, len(unique)*2)
		for _, s := range unique {
			pairs = append(pairs, s, "[REDACTED]")
		}
		replacer = strings.NewReplacer(pairs...)
	}

	return &Redactor{
		secrets:  unique,
		replacer: replacer,
	}
}

// Redact replaces URL user:pass credentials and registered secrets with [REDACTED].
func (r *Redactor) Redact(s string) string {
	if s == "" {
		return ""
	}
	out := urlCredsPattern.ReplaceAllString(s, `${1}[REDACTED]:[REDACTED]@`)
	if r != nil && r.replacer != nil {
		out = r.replacer.Replace(out)
	}
	return out
}

// ContainsSecret reports whether s contains any registered secret or embedded URL credentials.
func (r *Redactor) ContainsSecret(s string) bool {
	if s == "" {
		return false
	}
	if urlCredsPattern.MatchString(s) {
		return true
	}
	if r == nil {
		return false
	}
	for _, sec := range r.secrets {
		if strings.Contains(s, sec) {
			return true
		}
	}
	return false
}
