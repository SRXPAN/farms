package direction

import (
	"fmt"
	"math"
	"strings"
)

// Limits of the picture model on the weakest of three stills. They come from labelled local pairs
// (tests/fixtures/footage_pairs.json, adapters/ingestion/semantic_embed/evaluate.py) and are a starting point,
// not a proof: the set is small and holds six videos about one subject.
const (
	Floor = 0.23 // below it the picture shows something else
	Sure  = 0.27 // above it the tags do not have to agree
	Faint = 0.19 // a small object scores low: named by the tags, it goes to a person
	// Gain is the smallest difference worth changing a choice for.
	Gain = 0.03
	// MinMs is the shortest shot a viewer can read.
	MinMs = 1000
)

// States of a shot for a scene.
const (
	Fits   = "ok"
	Doubt  = "review"
	Reject = "reject"
)

// Unknown is the score of a picture nobody has compared.
var Unknown = math.NaN()

// Shot is everything the rules need to know about a shot.
type Shot struct {
	ID     string
	Title  string // of the source, as its author named it
	Tags   []string
	Ms     int64
	Found  []string // foreign things on the picture
	Text   string   // the label of PP-OCR
	Crop   *bool
	Rights string // why it may not be used, empty when it may
}

// Verdict is the same for a main shot, a spare one and a continuation.
type Verdict struct {
	State  string
	Rank   float64 // to compare shots of one scene
	Reason string
}

var foreign = map[string]string{"webcam": "чужа вебкамера", "hud": "ігровий інтерфейс", "captions": "чужі субтитри", "logo": "чужий логотип"}

// Unsafe is the part no choice of the author can skip: rights and foreign things on the picture.
func Unsafe(s Shot) string {
	if s.Rights != "" {
		return s.Rights
	}
	for _, thing := range append([]string{s.Text}, s.Found...) {
		if why := foreign[thing]; why != "" {
			return "на кадрі " + why
		}
	}
	return ""
}

// Judge says whether a shot shows what the scene needs. chosen is a shot picked by the author: its picture
// is not judged, its rights and safety are.
func Judge(n Need, visual string, s Shot, score float64, chosen bool) Verdict {
	no := func(why string) Verdict { return Verdict{State: Reject, Reason: why} }
	if why := Unsafe(s); why != "" {
		return no(why)
	}
	if chosen {
		return Verdict{State: Fits, Rank: 9, Reason: "обрано вручну"}
	}
	switch {
	case s.Crop != nil && !*s.Crop:
		return no("головне не вміщується у вертикальний кадр")
	case s.Ms < MinMs:
		return no(fmt.Sprintf("закороткий, %.1f с", float64(s.Ms)/1000))
	case n.Kind == Scheme && !n.Similar:
		return no("потрібна схема")
	case n.Kind == Host && !n.Similar:
		return no("потрібне пояснення ведучого")
	}
	if !n.Similar {
		// Only the source can say that this is the place itself, and only a person can believe it.
		if there, _ := named(n.Place, []string{s.Title}); !there {
			return no("схожий кадр не є кадром самої події")
		}
		n.Similar = true
		v := Judge(n, visual, s, score, false)
		if v.State == Fits {
			v.State, v.Rank = Doubt, v.Rank-1
		}
		if v.State == Doubt {
			v.Reason = "джерело називає «" + n.Place + "», перевірте місце й дату"
		}
		return v
	}
	for _, bad := range n.Avoid {
		if whole, _ := named(bad, s.Tags); whole {
			return no("показує те, чого в сцені не має бути: " + bad)
		}
	}
	full, part := "", ""
	for _, o := range n.Objects {
		whole, end := named(o, s.Tags)
		if whole && full == "" {
			full = o
		}
		if end && part == "" {
			part = o
		}
	}
	around := 0
	for _, w := range split(visual + " " + n.Place + " " + n.Time + " " + n.Action) {
		if !fillers[w] && !joints[w] && tagged(w, s.Tags) {
			around++
		}
	}
	bonus := 0.01 * float64(min(around, 3))
	if math.IsNaN(score) {
		switch {
		case full != "" || part != "" && around >= 2:
			return Verdict{Fits, 1 + Floor + bonus, "збіг за тегами: " + first(full, part)}
		case part != "":
			return Verdict{Doubt, Faint + bonus, "схоже за тегом «" + head(part) + "», картинку не порівняно"}
		}
		return no("теги не називають потрібного")
	}
	pct := fmt.Sprintf("схожість %.2f", score)
	switch {
	case score >= Sure || score >= Floor && (full != "" || part != ""):
		why := pct
		if named := first(full, part); named != "" {
			why += ", на кадрі " + named
		}
		return Verdict{Fits, 1 + score + bonus, why}
	case score >= Floor, score >= Faint && full != "":
		return Verdict{Doubt, score + bonus, pct + ", перегляньте кадр"}
	}
	return no(pct + ", кадр показує інше")
}

func first(list ...string) string {
	for _, s := range list {
		if s != "" {
			return s
		}
	}
	return ""
}

// named compares a phrase with the tags: all of its words, or only the last one that names the thing.
func named(phrase string, tags []string) (whole, end bool) {
	list := split(phrase)
	if len(list) == 0 {
		return false, false
	}
	whole = true
	for _, w := range list {
		whole = whole && tagged(w, tags)
	}
	return whole, tagged(list[len(list)-1], tags)
}

func tagged(word string, tags []string) bool {
	for _, tag := range tags {
		for _, w := range split(tag) {
			if alike(word, w) {
				return true
			}
		}
	}
	return false
}

// alike joins «road» with «roads» and «drive» with «driving».
func alike(a, b string) bool {
	if a == b {
		return true
	}
	if len(a) > len(b) {
		a, b = b, a
	}
	if len(a) < 3 {
		return false
	}
	if rest, ok := strings.CutPrefix(b, a); ok {
		return rest == "s" || rest == "es" || rest == "ed" || rest == "ing"
	}
	stem, silent := strings.CutSuffix(a, "e")
	return silent && len(stem) >= 3 && (b == stem+"ing" || b == stem+"es")
}
