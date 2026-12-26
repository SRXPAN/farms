package db

import (
	"strings"
	"unicode"
)

const maxCreditRunes = 200

// cleanCredit keeps an author or licence as one short line. It comes from a third-party page: control
// characters are dropped and links lose their signatures. An empty result means unknown.
func cleanCredit(raw string) string {
	words := strings.FieldsFunc(raw, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) })
	for i, w := range words {
		if strings.Contains(w, "://") {
			words[i] = SanitizeSourceURL(w)
		}
	}
	out := []rune(strings.Join(strings.Fields(strings.Join(words, " ")), " "))
	if len(out) > maxCreditRunes {
		out = append(out[:maxCreditRunes-1], '…')
	}
	return string(out)
}
