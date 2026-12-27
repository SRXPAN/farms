package speech

import (
	"errors"
	"fmt"
	"strings"
)

// Entry is a correction of the brand: how a name or a word is written and how it is said.
type Entry struct {
	Word string `json:"word"`
	Say  string `json:"say"`
}

// Limits of the dictionary. A longer one is a list of mistakes in the text, not of names.
const (
	MaxEntries = 100
	maxEntry   = 60
)

// CheckDict cleans the dictionary and refuses what cannot be spoken.
func CheckDict(list []Entry) ([]Entry, error) {
	if len(list) > MaxEntries {
		return nil, fmt.Errorf("словник вимови вміщує до %d слів", MaxEntries)
	}
	seen, out := map[string]bool{}, []Entry{}
	for _, e := range list {
		e.Word, e.Say = strings.Join(strings.Fields(e.Word), " "), strings.Join(strings.Fields(e.Say), " ")
		key := phrase(e.Word)
		switch {
		case key == "" || Bare(e.Say) == "":
			return nil, errors.New("у словнику вимови потрібні слово і його вимова")
		case len([]rune(e.Word)) > maxEntry || len([]rune(e.Say)) > maxEntry:
			return nil, fmt.Errorf("запис словника має бути до %d символів", maxEntry)
		case strings.ContainsAny(e.Word+e.Say, "<>{}\\"):
			return nil, errors.New("у словнику вимови дозволені лише слова")
		case seen[key]:
			return nil, fmt.Errorf("слово «%s» записано двічі", e.Word)
		}
		seen[key] = true
		out = append(out, e)
	}
	return out, nil
}

// phrase is the key of an entry: every word without its signs.
func phrase(s string) string {
	var parts []string
	for _, f := range strings.Fields(s) {
		if b := Bare(f); b != "" {
			parts = append(parts, b)
		}
	}
	return strings.Join(parts, " ")
}

// lookup finds the longest entry that starts at word i.
func lookup(dict []Entry, words []word, i int) []string {
	var best []string
	for _, e := range dict {
		want := strings.Fields(phrase(e.Word))
		if len(want) == 0 || len(want) <= len(best) || i+len(want) > len(words) {
			continue
		}
		same := true
		for k, w := range want {
			same = same && Bare(words[i+k].core) == w
		}
		if !same {
			continue
		}
		if says := spread(e.Say, len(want)); says != nil {
			best = says
		} else if len(want) > 1 { // fewer spoken words than written ones: the first word says it all
			best = append([]string{e.Say}, make([]string, len(want)-1)...)
		}
	}
	return best
}
