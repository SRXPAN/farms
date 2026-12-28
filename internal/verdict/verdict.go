// Package verdict turns what was found in a finished video into a score and a state. It reads no file and
// calls no model: the same findings always give the same answer.
package verdict

import (
	"cmp"
	"fmt"
	"slices"
)

// Version names the rules. A decision made by other rules is a decision about another video.
const Version = "e6.2"

// The parts of the score. Together they give 100.
const (
	Facts    = "facts"
	Logic    = "logic"
	Hook     = "hook"
	Shots    = "shots"
	Lines    = "lines"
	Voice    = "voice"
	Captions = "captions"
	Layout   = "layout"
	Answer   = "answer"
)

// Criterion is one part of the score.
type Criterion struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Weight int    `json:"weight"`
}

// Criteria are the parts in the order they are shown.
var Criteria = []Criterion{
	{Facts, "Факти та маркування вигадки", 20},
	{Logic, "Логіка й зв’язки", 15},
	{Hook, "Обіцянка хука", 15},
	{Shots, "Відповідність кадрів", 15},
	{Lines, "Внесок кожної репліки", 10},
	{Voice, "Озвучка", 10},
	{Captions, "Субтитри", 5},
	{Layout, "Композиція", 5},
	{Answer, "Відповідь у фіналі", 5},
}

// The levels of a finding. A block stops the video at any score. Unknown is a check that did not happen: it
// takes the points away without calling the video bad, and it never counts as passed.
const (
	Block   = "block"
	Must    = "must"
	Note    = "note"
	Unknown = "unknown"
)

// The targeted repairs the farm can do itself. An empty action needs a person.
const (
	Reshoot   = "shot"     // another shot in this scene, then the montage
	Redraw    = "graphic"  // the card of this scene again, then the montage
	Relayout  = "captions" // the subtitles again, then the montage
	Recompose = "render"   // the same plan once more
	Recheck   = "facts"    // the sources again: the farm reads them, only the author changes the lines
)

// Finding is one reason: what is wrong, where and when, and what to do.
type Finding struct {
	Code      string `json:"code"`
	Criterion string `json:"criterion"`
	Level     string `json:"level"`
	Scene     int    `json:"scene,omitempty"` // from 1, zero for the whole video
	At        int64  `json:"at_ms"`
	Why       string `json:"why"`
	Fix       string `json:"fix,omitempty"`
	By        string `json:"by"` // rules, file, critic or vision
	Action    string `json:"action,omitempty"`
}

// Key names a finding between two checks of the same video.
func (f Finding) Key() string { return fmt.Sprintf("%s:%d", f.Code, f.Scene) }

// Mark is the result of one criterion.
type Mark struct {
	Criterion
	Points  int  `json:"points"`
	Checked bool `json:"checked"`
}

// The states of a video. Unchecked is neither good nor bad: something that matters was not looked at.
const (
	Ready     = "ready"
	Fix       = "fix"
	Review    = "review"
	Stop      = "stop"
	Unchecked = "unchecked"
)

// Verdict is the answer about one file.
type Verdict struct {
	Rules    string    `json:"rules"`
	State    string    `json:"state"`
	Score    int       `json:"score"`   // the points that were really earned
	Checked  int       `json:"checked"` // the points that could be checked at all
	Marks    []Mark    `json:"marks"`
	Findings []Finding `json:"findings"`
}

// Judge counts the score. The order of the findings is by weight, then by time.
func Judge(found []Finding) Verdict {
	v := Verdict{Rules: Version, Findings: slices.Clone(found), Checked: 100}
	if v.Findings == nil {
		v.Findings = []Finding{}
	}
	lost, blocked, open := 0, false, false
	for _, c := range Criteria {
		m := Mark{Criterion: c, Checked: true}
		cost := 0
		for _, f := range found {
			if f.Criterion != c.ID {
				continue
			}
			switch f.Level {
			case Block:
				cost, blocked = cost+c.Weight, true
			case Must:
				cost, open = cost+(c.Weight+1)/2, true
			case Note:
				cost += max(1, c.Weight/10)
			default:
				m.Checked = false
			}
		}
		cost = min(cost, c.Weight)
		lost += cost
		if m.Checked {
			m.Points = c.Weight - cost
		} else {
			v.Checked -= c.Weight
		}
		v.Score += m.Points
		v.Marks = append(v.Marks, m)
	}
	v.State = stateOf(100-lost, blocked, open, v.Checked == 100)
	slices.SortStableFunc(v.Findings, func(a, b Finding) int {
		return cmp.Or(cmp.Compare(rank(a.Level), rank(b.Level)), cmp.Compare(a.At, b.At))
	})
	return v
}

// stateOf reads the best score the video can still have. What is already known to be wrong is said even when
// other checks are missing, but only a complete check without an open serious reason may say that the video is ready.
func stateOf(best int, blocked, open, complete bool) string {
	switch {
	case blocked || best < 50:
		return Stop
	case best < 70:
		return Review
	case best < 85 || open:
		return Fix
	case !complete:
		return Unchecked
	}
	return Ready
}

func rank(level string) int { return slices.Index([]string{Block, Must, Unknown, Note}, level) }

// Repairs lists the findings one automatic attempt may work on. It is empty when any serious reason needs a
// person or the video is too weak for a small repair.
func (v Verdict) Repairs() []Finding {
	lost := 0
	for _, m := range v.Marks {
		if m.Checked {
			lost += m.Weight - m.Points
		}
	}
	if 100-lost < 70 {
		return nil
	}
	var out []Finding
	for _, f := range v.Findings {
		if f.Level != Block && f.Level != Must {
			continue
		}
		if f.Action == "" || f.Action == Recheck {
			return nil
		}
		out = append(out, f)
	}
	return out
}

// Better reports progress of a repair: a serious reason is gone and none has come. Without progress another
// attempt would only cost time.
func Better(before []string, now Verdict) bool {
	open := 0
	for _, f := range now.Findings {
		if f.Level != Block && f.Level != Must {
			continue
		}
		if !slices.Contains(before, f.Key()) {
			return false
		}
		open++
	}
	return open < len(before)
}

// Keys names the serious findings.
func (v Verdict) Keys() []string {
	out := []string{}
	for _, f := range v.Findings {
		if (f.Level == Block || f.Level == Must) && !slices.Contains(out, f.Key()) {
			out = append(out, f.Key())
		}
	}
	return out
}
