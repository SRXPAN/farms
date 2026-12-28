package server

import (
	"cmp"
	"context"
	"os"
	"os/user"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"farms/internal/events"
)

// scrubber takes out of a message everything that belongs to the person: keys, names, texts, addresses and paths.
// It prefers to remove too much: a report without a word is still useful, a report with a token is not.
type scrubber struct {
	secrets *events.Redactor
	private *strings.Replacer
	roots   *strings.Replacer
}

const hidden = "[приховано]"

var (
	reEmail   = regexp.MustCompile(`[\p{L}\p{N}._%+-]+@[\p{L}\p{N}-]+(?:\.[\p{L}\p{N}-]+)+`)
	reURL     = regexp.MustCompile(`(?i)\b[a-z][a-z0-9+.-]*://[^\s"'«»<>]+`)
	reQuoted  = regexp.MustCompile("«[^»]*»|“[^”]*”|\"[^\"]*\"|`[^`]*`")
	reRooted  = regexp.MustCompile(`\[папка програми\][^"'«»:*?<>|\r\n]*`)
	rePlain   = regexp.MustCompile(`^(?:[\\/][A-Za-z0-9_.\-]+)+`)
	rePath    = regexp.MustCompile(`(?:\b[A-Za-z]:[\\/]|\\\\)[^"'«»:*?<>|\r\n]*`)
	reHandle  = regexp.MustCompile(`@[\p{L}\p{N}_.-]{2,}`)
	reIP      = regexp.MustCompile(`\b\d{1,3}(?:\.\d{1,3}){3}(?::\d+)?\b`)
	reHost    = regexp.MustCompile(`(?i)\b[a-z0-9-]+(?:\.[a-z0-9-]+)+:\d{2,5}\b|\b(?:[a-z0-9-]+\.)+(?:com|net|org|io|ua|eu|dev|app|me|co|info|tv|ai|xyz|site|online)\b`)
	rePhone   = regexp.MustCompile(`\+\d[\d\s()-]{7,}\d`)
	reBot     = regexp.MustCompile(`\b\d{6,}:[A-Za-z0-9_-]{20,}`)
	reKey     = regexp.MustCompile(`[A-Za-z0-9_+=-]{20,}`)
	reWork    = regexp.MustCompile(`^(?:var|src|clip|pub|top|acc|acct|brand|camp|job|shot)_[a-z0-9_]+$`)
	reDigit   = regexp.MustCompile(`\d`)
	reLetter  = regexp.MustCompile(`[A-Za-z]`)
	reFileExt = regexp.MustCompile(`\.\w{2,5}\b`)
)

func (s *Server) newScrubber(ctx context.Context) (*scrubber, error) {
	cfg, err := s.loadConfig()
	if err != nil {
		return nil, err
	}
	words, err := s.opts.Store.PrivateWords(ctx)
	if err != nil {
		return nil, err
	}
	d, err := s.firstRunDoc(ctx)
	if err != nil {
		return nil, err
	}
	words = append(words, d.Title, d.Text)
	if host, err := os.Hostname(); err == nil {
		words = append(words, host)
	}
	if me, err := user.Current(); err == nil {
		_, short, found := strings.Cut(me.Username, `\`)
		if !found {
			short = me.Username
		}
		words = append(words, me.Username, short, me.Name, me.Uid)
	}
	home, _ := os.UserHomeDir()
	if home != "" {
		words = append(words, filepath.Base(home))
	}
	return newScrubber(events.NewRedactor(cfg.SecretValues()...), words, []string{s.opts.Root, filepath.Dir(s.opts.EnvPath)}), nil
}

func newScrubber(secrets *events.Redactor, words, roots []string) *scrubber {
	longest := func(list []string) []string {
		slices.SortFunc(list, func(a, b string) int { return cmp.Or(cmp.Compare(len(b), len(a)), cmp.Compare(a, b)) })
		return slices.Compact(list)
	}
	var known, places []string
	for _, w := range words {
		w = strings.TrimPrefix(strings.TrimSpace(w), "@")
		if utf8.RuneCountInString(w) >= 3 {
			known = append(known, w, strings.ToLower(w), strings.ToUpper(w))
		}
	}
	for _, r := range roots {
		if len(filepath.Clean(r)) > 3 {
			places = append(places, filepath.Clean(r), filepath.ToSlash(filepath.Clean(r)))
		}
	}
	pairs := func(list []string, to string) *strings.Replacer {
		var out []string
		for _, v := range longest(list) {
			out = append(out, v, to)
		}
		return strings.NewReplacer(out...)
	}
	return &scrubber{secrets: secrets, private: pairs(known, hidden), roots: pairs(places, "[папка програми]")}
}

// clean returns one short line that can be shown to a stranger.
func (c *scrubber) clean(text string) string {
	text = c.secrets.Redact(strings.Join(strings.Fields(text), " "))
	text = reBot.ReplaceAllString(text, "[ключ]")
	text = c.roots.Replace(text)
	text = c.private.Replace(text)
	text = reEmail.ReplaceAllString(text, "[пошта]")
	text = reURL.ReplaceAllString(text, "[адреса]")
	text = reQuoted.ReplaceAllString(text, hidden)
	text = reRooted.ReplaceAllStringFunc(text, func(p string) string {
		rest := strings.TrimPrefix(p, "[папка програми]")
		plain := rePlain.FindString(rest)
		if tail := rest[len(plain):]; strings.HasPrefix(tail, `\`) || strings.HasPrefix(tail, "/") || reFileExt.MatchString(tail) {
			return "[папка програми]" + filepath.Dir(plain+"x") + `\[файл]`
		}
		return p
	})
	text = rePath.ReplaceAllString(text, "[шлях]")
	text = reHandle.ReplaceAllString(text, "[контакт]")
	text = reIP.ReplaceAllString(text, "[адреса]")
	text = reHost.ReplaceAllString(text, "[адреса]")
	text = rePhone.ReplaceAllString(text, "[телефон]")
	text = reKey.ReplaceAllStringFunc(text, func(w string) string {
		if reWork.MatchString(w) || !reDigit.MatchString(w) || !reLetter.MatchString(w) {
			return w
		}
		return "[ключ]"
	})
	if r := []rune(text); len(r) > 400 {
		text = string(r[:400]) + "…"
	}
	return text
}
