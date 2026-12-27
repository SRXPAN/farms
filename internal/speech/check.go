package speech

import (
	"fmt"
	"strings"
	"unicode"
)

// Heard is one word of a control transcription of the finished voice.
type Heard struct {
	Word string
	Prob float64 // 0 when the recognizer gives none
	At   int64   // ms
}

// Doubt is a place a person has to listen to. The text is never corrected by what was heard.
type Doubt struct {
	Want  string `json:"want"`
	Heard string `json:"heard"`
	Kind  string `json:"kind"` // number, name or word
	At    int64  `json:"at_ms"`
}

// Kinds of doubts.
const (
	Number = "number"
	Name   = "name"
	Word   = "word"
)

// Result compares a voice with its text.
type Result struct {
	Words   int     `json:"words"`
	Matched int     `json:"matched"`
	Doubts  []Doubt `json:"doubts,omitempty"`
}

const (
	unsure     = 0.4  // a number or a name recognized with less is not proof
	alike      = 0.62 // share of common letters of two spellings of one word
	enoughSame = 0.8  // below this share of recognized words the whole voice needs an ear
)

// Clear reports whether nothing needs an ear.
func (r Result) Clear() bool { return len(r.Doubts) == 0 && r.Words > 0 }

// Compare looks for every spoken word in what was heard. Numbers and names must be recognized for sure, other
// words count together.
func Compare(tokens []Token, heard []Heard, lang string, dict []Entry) Result {
	type part struct {
		text string
		ref  int
	}
	var want, got []part
	for i, t := range tokens {
		for _, w := range strings.Fields(t.Say) {
			if b := Bare(w); b != "" {
				want = append(want, part{b, i})
			}
		}
	}
	line := make([]string, len(heard))
	for i, h := range heard {
		line[i] = strings.TrimSpace(h.Word)
	}
	k := 0
	for _, t := range Plan(strings.Join(line, " "), lang, dict) {
		for _, w := range strings.Fields(t.Say) {
			if b := Bare(w); b != "" {
				got = append(got, part{b, min(k, len(heard)-1)})
			}
		}
		k += len(strings.Fields(t.Screen))
	}

	// Edit distance over words. A similar spelling is a cheap replacement.
	rows := make([][]float64, len(want)+1)
	for i := range rows {
		rows[i] = make([]float64, len(got)+1)
		rows[i][0] = float64(i)
	}
	for j := range got {
		rows[0][j+1] = float64(j + 1)
	}
	for i := range want {
		for j := range got {
			rows[i+1][j+1] = min(rows[i][j]+1.4*(1-similar(want[i].text, got[j].text)), rows[i][j+1]+1, rows[i+1][j]+1)
		}
	}
	score, first := make([]float64, len(tokens)), make([]int, len(tokens))
	size := make([]int, len(tokens))
	for i := range first {
		first[i] = -1
	}
	place := 0
	for i, j := len(want), len(got); i > 0; {
		s := 0.0
		if j > 0 {
			s = similar(want[i-1].text, got[j-1].text)
		}
		ref := want[i-1].ref
		switch {
		case j > 0 && rows[i][j] == rows[i-1][j-1]+1.4*(1-s):
			score[ref] += s
			place, first[ref] = got[j-1].ref, got[j-1].ref
			i, j = i-1, j-1
		case rows[i][j] == rows[i-1][j]+1:
			if first[ref] < 0 {
				first[ref] = place
			}
			i--
		default:
			j--
			continue
		}
		size[ref]++
	}

	out := Result{Words: len(tokens)}
	for i, t := range tokens {
		at := max(0, first[i])
		same := size[i] > 0 && score[i]/float64(size[i]) >= alike
		kind := kindOf(tokens, i, dict)
		var h Heard
		if at < len(heard) {
			h = heard[at]
		}
		if kind == Number && !same {
			same = holds(numbers(t.Screen), heard[max(0, min(at, len(heard))-2):min(len(heard), at+size[i]+3)])
		}
		if same && (kind == Word || h.Prob == 0 || h.Prob >= unsure) {
			out.Matched++
			continue
		}
		if kind != Word {
			out.Doubts = append(out.Doubts, Doubt{Want: t.Screen, Heard: strings.TrimSpace(h.Word), Kind: kind, At: h.At})
		}
	}
	if out.Words > 0 && float64(out.Matched) < enoughSame*float64(out.Words) {
		out.Doubts = append(out.Doubts, Doubt{Want: fmt.Sprintf("%d слів", out.Words), Heard: fmt.Sprintf("%d слів", out.Matched), Kind: Word})
	}
	return out
}

// kindOf finds numbers and names: a capital letter inside a sentence or a word from the dictionary.
func kindOf(tokens []Token, i int, dict []Entry) string {
	screen := tokens[i].Screen
	if strings.ContainsFunc(screen, unicode.IsDigit) {
		return Number
	}
	for _, e := range dict {
		if phrase(e.Word) == phrase(screen) {
			return Name
		}
	}
	core := strings.TrimLeftFunc(screen, func(r rune) bool { return !unicode.IsLetter(r) })
	if i > 0 && startsUpper(core) && !strings.ContainsAny(tokens[i-1].Screen, ".!?…:") && len([]rune(Bare(core))) > 1 {
		return Name
	}
	return Word
}

// numbers lists the digits of a token as they are heard: «09:00–12:00» is 9 and 12.
func numbers(s string) []string {
	var out []string
	for _, group := range strings.FieldsFunc(s, func(r rune) bool { return !unicode.IsDigit(r) }) {
		if n := strings.TrimLeft(group, "0"); n != "" {
			out = append(out, n)
		}
	}
	return out
}

func holds(want []string, heard []Heard) bool {
	have := map[string]bool{}
	joined := ""
	for _, h := range heard {
		for _, n := range numbers(h.Word) {
			have[n] = true
		}
		joined += strings.Join(numbers(h.Word), "")
	}
	for _, n := range want {
		if !have[n] && !strings.Contains(joined, n) {
			return false
		}
	}
	return len(want) > 0
}

// similar is 1 for the same word and 0 for words without common letters in order.
func similar(a, b string) float64 {
	if a == b {
		return 1
	}
	x, y := []rune(a), []rune(b)
	row := make([]int, len(y)+1)
	for j := range row {
		row[j] = j
	}
	for i := range x {
		last := row[0]
		row[0] = i + 1
		for j := range y {
			cost := 1
			if x[i] == y[j] {
				cost = 0
			}
			last, row[j+1] = row[j+1], min(last+cost, row[j]+1, row[j+1]+1)
		}
	}
	return 1 - float64(row[len(y)])/float64(max(len(x), len(y)))
}
