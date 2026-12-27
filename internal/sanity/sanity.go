// Package sanity enforces the Content Sanity Gate for language matching, LLM refusal detection, stopword euphemisms, and speaking-rate duration bounds.
package sanity

import (
	"errors"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"farms/internal/models"
)

// ErrContentRejected signals that generated content failed the Content Sanity Gate.
var ErrContentRejected = errors.New(string(models.CoreErrContentRejected))

// CheckOptions configures target brand language and optional WPM bounds for script validation.
type CheckOptions struct {
	Language          string
	TargetDurationSec float64
	MinWPM            float64
	MaxWPM            float64
}

type blacklistEntry struct {
	trigger     string
	replacement string
}

// Gate validates LLM scripts and captions against language, refusal, blacklist, and pacing rules.
type Gate struct {
	stopwords  map[string]map[string]struct{}
	refusals   map[string][]string
	blacklists map[string][]blacklistEntry
}

// NormalizeLang extracts the lowercase primary BCP-47 subtag (e.g. "uk-UA" -> "uk").
func NormalizeLang(bcp47 string) string {
	s := strings.ToLower(strings.TrimSpace(bcp47))
	if idx := strings.IndexAny(s, "-_"); idx >= 0 {
		s = s[:idx]
	}
	return s
}

// Supports requires all language safety resources before any paid generation.
func (g *Gate) Supports(language string) bool {
	lang := NormalizeLang(language)
	return g != nil && len(g.stopwords[lang]) > 0 && len(g.refusals[lang]) > 0 && len(g.blacklists[lang]) > 0
}

// SanitizeAndCheck validates text against AI refusals, applies blacklist euphemisms,
// verifies target language alignment, and optionally enforces speaking-rate WPM limits.
func (g *Gate) SanitizeAndCheck(text string, opts CheckOptions) (string, error) {
	cleaned := strings.TrimSpace(text)
	if cleaned == "" {
		return "", fmt.Errorf("%w: порожній текст", ErrContentRejected)
	}

	lang := NormalizeLang(opts.Language)
	if lang == "" {
		return "", fmt.Errorf("%w: не вказано мову бренду", ErrContentRejected)
	}

	low := strings.ToLower(cleaned)
	for _, refLang := range uniqueStrings(lang, "en") {
		for _, phrase := range g.refusals[refLang] {
			if strings.Contains(low, phrase) {
				return "", fmt.Errorf("%w: виявлено шаблонну відмову LLM (%q)", ErrContentRejected, phrase)
			}
		}
	}

	sanitized := applyBlacklist(cleaned, g.blacklists[lang])
	if err := g.checkLanguage(sanitized, lang); err != nil {
		return "", err
	}

	words := tokenizeWords(sanitized)
	if opts.TargetDurationSec > 0 {
		minWPM := opts.MinWPM
		if minWPM <= 0 {
			minWPM = 130
		}
		maxWPM := opts.MaxWPM
		if maxWPM <= 0 {
			maxWPM = 160
		}
		wpm := float64(len(words)) / (opts.TargetDurationSec / 60.0)
		if wpm < minWPM || wpm > maxWPM {
			return "", fmt.Errorf(
				"%w: темп мовлення %.1f слів/хв поза допустимим діапазоном [%.0f..%.0f] для %.1fs",
				ErrContentRejected, wpm, minWPM, maxWPM, opts.TargetDurationSec,
			)
		}
	}

	return sanitized, nil
}

func (g *Gate) checkLanguage(text, lang string) error {
	var cyrillic, latin int
	for _, r := range text {
		if !unicode.IsLetter(r) {
			continue
		}
		if unicode.In(r, unicode.Cyrillic) {
			cyrillic++
		} else if unicode.In(r, unicode.Latin) {
			latin++
		}
	}
	if lang == "uk" && cyrillic <= latin {
		return fmt.Errorf("%w: невідповідність абетки для мови %q (cyr=%d, lat=%d)", ErrContentRejected, lang, cyrillic, latin)
	}
	if lang != "uk" && (lang == "en" || lang == "pl" || lang == "es" || lang == "de" || lang == "fr") && cyrillic > latin {
		return fmt.Errorf("%w: невідповідність абетки для мови %q (cyr=%d, lat=%d)", ErrContentRejected, lang, cyrillic, latin)
	}

	words := tokenizeWords(text)
	targetStops := g.stopwords[lang]
	if len(words) < 6 || len(targetStops) == 0 {
		return nil
	}

	hits := make(map[string]int, len(g.stopwords))
	for lCode, set := range g.stopwords {
		cnt := 0
		for _, w := range words {
			if _, ok := set[w]; ok {
				cnt++
			}
		}
		hits[lCode] = cnt
	}

	targetHits := hits[lang]
	bestOther := 0
	bestOtherLang := ""
	for lCode, cnt := range hits {
		if lCode != lang && cnt > bestOther {
			bestOther = cnt
			bestOtherLang = lCode
		}
	}
	if lang == "uk" && targetHits == 0 && len(words) < 15 && !strings.ContainsAny(strings.ToLower(text), "ыэъё") {
		return nil // a short caption without function words; its letters already name the language
	}
	if targetHits == 0 || targetHits < bestOther {
		return fmt.Errorf("%w: текст не відповідає мові бренду %q (збіги %s=%d, %s=%d)", ErrContentRejected, lang, lang, targetHits, bestOtherLang, bestOther)
	}
	if len(words) >= 15 && float64(targetHits)/float64(len(words)) < 0.05 {
		return fmt.Errorf("%w: занизька частка стоп-слів для мови %q (%d/%d)", ErrContentRejected, lang, targetHits, len(words))
	}
	return nil
}

func applyBlacklist(text string, entries []blacklistEntry) string {
	out := text
	for _, e := range entries {
		out = replaceWholeWordFold(out, e.trigger, e.replacement)
	}
	return out
}

func replaceWholeWordFold(text, trigger, replacement string) string {
	lowText := strings.ToLower(text)
	if !strings.Contains(lowText, trigger) || len(lowText) != len(text) {
		// Fall back to rune-safe word replacement when case folding changes byte lengths.
		return replaceWordsByRunes(text, trigger, replacement)
	}
	var b strings.Builder
	i := 0
	for i < len(text) {
		idx := strings.Index(lowText[i:], trigger)
		if idx < 0 {
			b.WriteString(text[i:])
			break
		}
		start := i + idx
		end := start + len(trigger)
		prevOK := start == 0 || !isWordRuneBefore(text[:start])
		nextOK := end == len(text) || !isWordRuneAfter(text[end:])
		if prevOK && nextOK {
			b.WriteString(text[i:start])
			b.WriteString(replacement)
		} else {
			b.WriteString(text[i:end])
		}
		i = end
	}
	return b.String()
}

func replaceWordsByRunes(text, trigger, replacement string) string {
	var b strings.Builder
	var tok strings.Builder
	flush := func() {
		if tok.Len() == 0 {
			return
		}
		w := tok.String()
		if strings.EqualFold(w, trigger) {
			b.WriteString(replacement)
		} else {
			b.WriteString(w)
		}
		tok.Reset()
	}
	for _, r := range text {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			tok.WriteRune(r)
		} else {
			flush()
			b.WriteRune(r)
		}
	}
	flush()
	return b.String()
}

func isWordRuneBefore(s string) bool {
	r, _ := utf8.DecodeLastRuneInString(s)
	return unicode.IsLetter(r) || unicode.IsDigit(r)
}

func isWordRuneAfter(s string) bool {
	r, _ := utf8.DecodeRuneInString(s)
	return unicode.IsLetter(r) || unicode.IsDigit(r)
}

func tokenizeWords(text string) []string {
	return strings.FieldsFunc(strings.ToLower(text), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
}

func uniqueStrings(vals ...string) []string {
	seen := make(map[string]struct{}, len(vals))
	var out []string
	for _, v := range vals {
		if v == "" {
			continue
		}
		if _, ok := seen[v]; ok {
			continue
		}
		seen[v] = struct{}{}
		out = append(out, v)
	}
	return out
}
