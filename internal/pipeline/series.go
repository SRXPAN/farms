package pipeline

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"slices"

	"farms/internal/db"
)

const (
	seriesWorks = 20 // how many earlier videos are read
	seriesHabit = 3  // fewer videos cannot tell a habit of the brand from a chance
	seriesSame  = 3  // the most lines or shots named in one report
)

// What two videos of one brand can share.
const (
	samePromise = "promise"
	sameOpening = "opening"
	sameLine    = "line"
	sameEnding  = "ending"
	sameShot    = "shot"
	samePlan    = "plan"
	sameMoves   = "moves"
	sameGraphic = "graphics"
)

// SeriesReport compares a video with the earlier ones of its brand. It is advice: the score and the state of the
// decision never read it.
type SeriesReport struct {
	Works   int           `json:"works"`          // earlier videos that were compared
	Broken  int           `json:"broken"`         // earlier videos whose script could not be read
	Note    string        `json:"note,omitempty"` // why nothing was compared
	Repeats []SeriesMatch `json:"repeats"`
	Habits  []SeriesMatch `json:"habits"` // most videos of the brand have it: a greeting, an intro, a closing phrase
}

// SeriesMatch is one thing both videos have and one way to change it.
type SeriesMatch struct {
	Kind  string     `json:"kind"`
	Scene int        `json:"scene"`
	At    int64      `json:"at_ms"`
	What  string     `json:"what"`
	With  SeriesWork `json:"with"` // the latest earlier video that has it
	Seen  int        `json:"seen"` // in how many of the earlier videos
	Try   string     `json:"try,omitempty"`
}

// SeriesWork names the place in the earlier video.
type SeriesWork struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Scene int    `json:"scene"`
	At    int64  `json:"at_ms"`
}

// compareSeries looks for what the video shares with the earlier ones, the newest of them first.
func compareSeries(now work, past []work) SeriesReport {
	out := SeriesReport{Works: len(past), Repeats: []SeriesMatch{}, Habits: []SeriesMatch{}}
	if len(past) == 0 || len(now.sb.Scenes) == 0 {
		return out
	}
	// add asks every earlier video for the scene that has the same thing, zero means none.
	add := func(kind string, scene int, what, try string, find func(work) int) bool {
		m := SeriesMatch{Kind: kind, Scene: scene, At: now.start(scene), What: what, Try: try}
		for _, w := range past {
			if at := find(w); at > 0 {
				if m.Seen++; m.Seen == 1 {
					m.With = SeriesWork{ID: w.id, Title: w.title(), Scene: at, At: w.start(at)}
				}
			}
		}
		if m.Seen == 0 {
			return false
		}
		// The order of the shots and the gestures come from the rules of the farm, so there a frequent repeat is a
		// monotony. Words and shots are chosen: what most videos have is a mark of the brand.
		chosen := !slices.Contains([]string{samePlan, sameMoves, sameGraphic}, kind)
		if chosen && len(past) >= seriesHabit && m.Seen*2 > len(past) {
			m.Try = ""
			out.Habits = append(out.Habits, m)
			return false
		}
		out.Repeats = append(out.Repeats, m)
		return true
	}
	last := len(now.sb.Scenes)
	first, end := now.fresh(past, false), now.fresh(past, true)

	if hook := now.sb.HookText; hook != "" {
		add(samePromise, 1, "Обіцянка ролика: «"+hook+"»", unused(end, "Винеси в напис подію ", "Винеси в напис те, чого ще не було в роликах бренду"), func(w work) int {
			return yes(alike(w.sb.HookText, hook, 3) || alike(w.sb.Promise, now.sb.Promise, 3))
		})
	}
	opening := now.sb.Scenes[0].said()
	add(sameOpening, 1, "Вступ: «"+opening+"»", unused(first, "Почни одразу з події ", "Почни з деталі, якої ще не було в роликах бренду"), func(w work) int {
		return yes(alike(w.sb.Scenes[0].said(), opening, 3))
	})
	for i, named := 1, 0; i < last-1 && named < seriesSame; i++ {
		text := now.sb.Scenes[i].said()
		if add(sameLine, i+1, "Репліка: «"+text+"»", "Заміни репліку деталлю, яка є лише в цій темі", func(w work) int {
			return w.says(text, 4)
		}) {
			named++
		}
	}
	if last > 1 {
		ending := now.sb.Scenes[last-1].said()
		add(sameEnding, last, "Фінал: «"+ending+"»", unused(end, "Заверши наслідком ", "Заверши іншим наслідком саме цієї теми"), func(w work) int {
			if n := len(w.sb.Scenes); alike(w.sb.Scenes[n-1].said(), ending, 3) {
				return n
			}
			return 0
		})
	}
	named := 0
	for _, s := range now.shots() {
		if named == seriesSame {
			break
		}
		if add(sameShot, s.scene, "Той самий кадр", now.spare(s, past), func(w work) int { return w.sceneWith(s.is) }) {
			named++
		}
	}
	now.montage(add)
	slices.SortStableFunc(out.Repeats, func(a, b SeriesMatch) int { return cmp.Compare(a.At, b.At) })
	return out
}

// montage compares what the viewer sees between the words. One kind of scene all the way is the style of the brand,
// not an order.
func (w work) montage(add func(kind string, scene int, what, try string, find func(work) int) bool) {
	if plan := w.plan(); kindsOf(plan) > 1 {
		s := middleOfRun(plan)
		add(samePlan, s.scene, "Така сама послідовність планів", fmt.Sprintf("Покажи сцену %d інакше: %s", s.scene, otherShow(s.is)), func(old work) int {
			got := old.plan()
			return yes(kindsOf(got) > 1 && sameOrder(plan, got, 5))
		})
	}
	if moves := w.moves(); len(moves) > 0 {
		s := middleOfRun(moves)
		add(sameMoves, s.scene, "Такі самі емоції й жести ведучого в такому самому порядку", fmt.Sprintf("Дай ведучому в сцені %d емоцію «%s»", s.scene, otherFeeling(moves)), func(old work) int {
			return yes(sameOrder(moves, old.moves(), 4))
		})
	}
	if cards := w.graphics(); len(cards) > 1 {
		s := cards[len(cards)-1]
		add(sameGraphic, s.scene, "Такі самі графічні картки в такому самому порядку", fmt.Sprintf("Розкажи сцену %d ведучим без картки", s.scene), func(old work) int {
			if got := old.graphics(); sameOrder(cards, got, 2) {
				return got[0].scene
			}
			return 0
		})
	}
}

func yes(ok bool) int {
	if ok {
		return 1
	}
	return 0
}

// series reads the history of the brand. A history that cannot be read is said, and it never stops the check.
func (e *Engine) series(ctx context.Context, in *finalInput) *SeriesReport {
	rows, err := e.Store.BrandWorks(ctx, in.v.ID, seriesWorks)
	if err != nil {
		return &SeriesReport{Note: "Попередні ролики бренду не вдалося прочитати", Repeats: []SeriesMatch{}, Habits: []SeriesMatch{}}
	}
	past, broken := pastWorks(rows)
	out := compareSeries(work{in.v.ID, in.sb, in.m}, past)
	switch out.Broken = broken; {
	case len(past) > 0:
	case broken > 0:
		out.Note = "Сценарії попередніх роликів пошкоджені, порівняти нема з чим"
	default:
		out.Note = "Перший зразок бренду, порівнювати ще нема з чим"
	}
	return &out
}

// pastWorks skips the videos without scenes, such as cut clips, and counts the ones that cannot be read.
func pastWorks(rows []db.PastWork) (out []work, broken int) {
	for _, r := range rows {
		w := work{id: r.ID}
		if json.Unmarshal([]byte(r.Script), &w.sb) != nil {
			broken++
			continue
		}
		if json.Unmarshal([]byte(r.Manifest), &w.m) != nil {
			w.m = renderManifest{} // the words can still be compared
		}
		if len(w.sb.Scenes) > 0 {
			out = append(out, w)
		}
	}
	return out, broken
}
