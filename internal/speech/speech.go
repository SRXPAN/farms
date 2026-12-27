// Package speech plans how a line is spoken. The viewer reads the short written form («2024», «09:00»), the
// voice gets the same thing in words. Every written word keeps its own spoken words, so the time measured on
// the voice always finds its way back to the screen. The package only transforms text.
package speech

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// Token is one written word and what the voice says for it.
type Token struct {
	Screen string `json:"screen"`
	Say    string `json:"say"`
}

// Changed reports whether the voice says something else than the screen shows.
func (t Token) Changed() bool { return Bare(t.Screen) != Bare(t.Say) }

// language is the set of rules of one language. Say reads the word at i and may look around. It returns the
// spoken form of the next n words, one entry for each of them, or nothing when the engine reads them well.
type language interface {
	say(words []word, i int) []string
}

// word is a written word taken apart: the punctuation around it is not spoken.
type word struct{ lead, core, tail string }

func (w word) low() string { return strings.ToLower(w.core) }

// ends reports a word that closes a sentence or a clause, so the next word does not belong to it.
func (w word) ends() bool { return strings.ContainsAny(w.tail, ".,!?;:…)") }

var languages = map[string]language{"uk": ukrainian{}, "en": english{}, "de": german{}}

// Reads reports whether the package has number and date rules for a language. For the others the engine reads
// the digits by itself and only the dictionary of the brand applies.
func Reads(lang string) bool { return languages[primary(lang)] != nil }

func primary(lang string) string {
	tag, _, _ := strings.Cut(strings.ToLower(strings.ReplaceAll(lang, "_", "-")), "-")
	return tag
}

// Plan pairs every written word of a line with its spoken form. The dictionary of the brand comes first.
func Plan(text, lang string, dict []Entry) []Token {
	words := split(text)
	rules := languages[primary(lang)]
	if g, ok := rules.(english); ok {
		g.british = strings.HasPrefix(strings.ToLower(strings.ReplaceAll(lang, "_", "-")), "en-gb")
		rules = g
	}
	var out []Token
	for i := 0; i < len(words); {
		says := lookup(dict, words, i)
		if says == nil && rules != nil {
			says = rules.say(words, i)
		}
		if len(says) == 0 {
			says = []string{words[i].core}
		}
		for k, say := range says {
			w := words[i+k]
			tail := ""
			if k == len(says)-1 && !(short(w, say) && i+k+1 < len(words) && (titles[w.low()] || !startsUpper(words[i+k+1].core))) {
				tail = w.tail
			}
			if Bare(say) == "" && len(out) > 0 { // said together with the word before it
				out[len(out)-1].Screen += " " + w.lead + w.core + w.tail
				out[len(out)-1].Say = strings.TrimSpace(out[len(out)-1].Say+" "+say) + tail
				continue
			}
			out = append(out, Token{Screen: w.lead + w.core + w.tail, Say: w.lead + say + tail})
		}
		i += len(says)
	}
	return out
}

// titles stand before a name, so a capital letter after their point starts no sentence.
var titles = setOf("м вул просп dr mr mrs nr no vs")

// short reports an abbreviation: its point does not end the sentence, and the voice would stop at it.
func short(w word, say string) bool {
	return strings.HasPrefix(w.tail, ".") && Bare(say) != Bare(w.core) && !strings.ContainsFunc(w.core, unicode.IsDigit)
}

// startsUpper reports a name or the beginning of a sentence.
func startsUpper(s string) bool {
	r, _ := utf8.DecodeRuneInString(s)
	return unicode.IsUpper(r)
}

// split cuts a line at the spaces. A lonely dash belongs to the word before it.
func split(text string) []word {
	var out []word
	for _, f := range strings.Fields(text) {
		w := parse(f)
		if w.core == "" {
			if len(out) > 0 {
				out[len(out)-1].tail += " " + f
			}
			continue
		}
		out = append(out, w)
	}
	return out
}

func parse(field string) word {
	spoken := func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }
	if sign := strings.TrimRight(field, ".,!?;:"); sign != "" && strings.Contains("% € $ £ ₴ ° № &", sign) {
		return word{"", sign, field[len(sign):]}
	}
	start := strings.IndexFunc(field, func(r rune) bool { return spoken(r) || strings.ContainsRune("$€£₴№−+", r) })
	if start < 0 || !strings.ContainsFunc(field, spoken) {
		return word{}
	}
	if start > 0 && field[start-1] == '-' && unicode.IsDigit(rune(field[start])) {
		start-- // a minus, not a dash
	}
	end := strings.LastIndexFunc(field, func(r rune) bool { return spoken(r) || strings.ContainsRune("%°€$£₴²³", r) })
	_, size := utf8.DecodeRuneInString(field[end:])
	return word{field[:start], field[start : end+size], field[end+size:]}
}

// Bare is a word without case and signs, for comparing.
func Bare(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return unicode.ToLower(r)
		}
		return -1
	}, s)
}

// Say joins the spoken words of a line.
func Say(tokens []Token) string {
	parts := make([]string, len(tokens))
	for i, t := range tokens {
		parts[i] = t.Say
	}
	return strings.Join(parts, " ")
}

// spread gives n written words their part of a phrase. The first word takes everything that is left over.
func spread(phrase string, n int) []string {
	said := strings.Fields(phrase)
	if n < 1 || len(said) < n {
		return nil
	}
	first := len(said) - n + 1
	out := []string{strings.Join(said[:first], " ")}
	return append(out, said[first:]...)
}
