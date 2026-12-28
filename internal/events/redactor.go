// Package events provides secret redaction, rotating structured logging,
// and the SQLite-backed PipelineEvent bus.
package events

import (
	"maps"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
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

var shared struct {
	sync.RWMutex
	known    map[string]bool
	redactor *Redactor
}

// Protect adds values to every redactor of the process. A key entered while the program runs is hidden from the logs
// that were opened before it, and a removed key stays hidden.
func Protect(values ...string) {
	var fresh []string
	shared.RLock()
	for _, v := range values {
		if v = strings.TrimSpace(v); len(v) >= 4 && !shared.known[v] {
			fresh = append(fresh, v)
		}
	}
	shared.RUnlock()
	if len(fresh) == 0 {
		return
	}
	shared.Lock()
	defer shared.Unlock()
	if shared.known == nil {
		shared.known = map[string]bool{}
	}
	for _, v := range fresh {
		shared.known[v] = true
	}
	shared.redactor = NewRedactor(slices.Collect(maps.Keys(shared.known))...)
}

// Shared hides the protected values and the credentials of addresses.
func Shared(s string) string { return (*Redactor)(nil).Redact(s) }

func protected() *Redactor {
	shared.RLock()
	defer shared.RUnlock()
	return shared.redactor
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
	if all := protected(); all != nil && all != r {
		out = all.replacer.Replace(out)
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
	for _, set := range []*Redactor{r, protected()} {
		if set != nil && slices.ContainsFunc(set.secrets, func(sec string) bool { return strings.Contains(s, sec) }) {
			return true
		}
	}
	return false
}
