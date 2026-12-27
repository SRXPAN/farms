package staging

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

const amount = `([0-9]+(?:[.,:][0-9]+)*(?:\s?%)?)`

var (
	valued = regexp.MustCompile(`([№#]\s?)?` + amount + `(?:\s?[–—-]\s?` + amount + `|\s(?:до|to|bis|do|a|à)\s` + amount + `)?`)
	clause = regexp.MustCompile(`[.!?;,:]\s`)
	joints = strings.Fields("з із від о об у в на до за по at from in of to on by and is the a а і та")
)

// Derive makes a graphic of a line that names a proven number, when the writer offered none.
func Derive(line, need string, ev Evidence) *Graphic {
	var best []int
	for _, m := range valued.FindAllStringSubmatchIndex(line, -1) {
		if m[2] < 0 && (best == nil || m[1]-m[0] > best[1]-best[0]) { // «№7» is a name, not a quantity
			best = m
		}
	}
	if best == nil {
		return nil
	}
	value := strings.TrimSpace(line[best[4]:best[5]])
	for _, k := range []int{6, 8} {
		if best[k] >= 0 {
			value += "–" + strings.TrimSpace(line[best[k]:best[k+1]])
		}
	}
	g := Graphic{Kind: Number, Value: value, Text: around(line, best[0], best[1])}
	out, err := g.Prove(line, need, ev)
	if err != nil || g.Text == "" {
		return nil
	}
	return out
}

// around returns the words next to a number, without the number itself: a big value needs a name.
func around(line string, from, to int) string {
	before, after := line[:from], line[to:]
	if all := clause.FindAllStringIndex(before, -1); all != nil {
		before = before[all[len(all)-1][1]:]
	}
	if at := clause.FindStringIndex(after + " "); at != nil {
		after = after[:at[0]]
	}
	words := strings.Fields(before)
	for len(words) > 0 && joint(words[len(words)-1]) {
		words = words[:len(words)-1]
	}
	first := 1 // cut the far end of the text before the number
	if len(words) < 2 {
		words, first = strings.Fields(after), 0
	}
	for len(words) > 1 && utf8.RuneCountInString(strings.Join(words, " ")) > 60 {
		words = words[first : len(words)-1+first]
	}
	return strings.Trim(strings.Join(words, " "), " ,.;:!?–—-")
}

func joint(w string) bool {
	for _, j := range joints {
		if strings.EqualFold(w, j) {
			return true
		}
	}
	return false
}
