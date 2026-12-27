package editorial

import (
	"slices"
	"strings"
	"unicode"

	"farms/internal/research"
)

func isWord(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '\'' }

// Concept is one short idea of a video. Several of them come in one answer of the model.
type Concept struct {
	Genre   string   `json:"genre"`
	Title   string   `json:"title"`
	Hook    string   `json:"hook"`
	Promise string   `json:"promise"` // the question the viewer stays for
	Answer  string   `json:"answer"`
	Facts   []string `json:"facts"`
	Benefit string   `json:"benefit"` // what the viewer gets
	Fit     int      `json:"fit"`     // 0..3, how it suits the narrator
	Score   float64  `json:"score,omitempty"`
	Reason  string   `json:"reason,omitempty"`
}

// Clean drops the ideas nobody can tell honestly: an unknown genre, no answer, invented numbers or facts.
func Clean(list []Concept, allowed []Genre, r Rules) []Concept {
	usable := map[string]bool{}
	if r.Report != nil {
		for _, f := range r.Report.Usable() {
			usable[f.ID] = true
		}
	}
	checked := r.Report != nil && r.Report.Kind != "fiction"
	var out []Concept
	for _, c := range list {
		c.Facts = slices.DeleteFunc(slices.Clone(c.Facts), func(id string) bool { return !usable[id] })
		slices.Sort(c.Facts)
		c.Facts = slices.Compact(c.Facts)
		c.Title, c.Answer = strings.TrimSpace(c.Title), strings.TrimSpace(c.Answer)
		_, size := research.Overlap(c.Answer, "")
		invented := slices.ContainsFunc(r.Numbers("", strings.Join([]string{c.Title, c.Hook, c.Promise, c.Answer}, ". ")), func(p Problem) bool { return p.Level == Block })
		if !slices.ContainsFunc(allowed, func(g Genre) bool { return g.ID == c.Genre }) || c.Title == "" || strings.TrimSpace(c.Promise) == "" ||
			size == 0 || invented || checked && len(c.Facts) == 0 {
			continue
		}
		out = append(out, c)
	}
	return out
}

// Rank orders the ideas by evidence, novelty, benefit and the narrator, in this order of weight.
// near is the similarity of an idea to the closest used angle, 0..1. An equal score keeps the order of
// the model: without measurements there is no invented winner.
func Rank(list []Concept, near func(Concept) float64) []Concept {
	out := slices.Clone(list)
	for i := range out {
		c := &out[i]
		novelty := 1 - near(*c)
		benefit := 0.0
		if _, size := research.Overlap(c.Benefit, ""); size >= 2 {
			benefit = 1
		}
		c.Score = 2*float64(min(3, len(c.Facts))) + 4*novelty + benefit + 0.5*float64(max(0, min(3, c.Fit)))
		var why []string
		if len(c.Facts) > 0 {
			why = append(why, "спирається на "+strings.Join(c.Facts, ", "))
		}
		if novelty > 0.5 {
			why = append(why, "новий кут")
		}
		if benefit > 0 {
			why = append(why, "користь: "+strings.TrimSpace(c.Benefit))
		}
		c.Reason = strings.Join(why, " · ")
	}
	slices.SortStableFunc(out, func(a, b Concept) int {
		switch {
		case a.Score > b.Score:
			return -1
		case a.Score < b.Score:
			return 1
		}
		return 0
	})
	return out
}
