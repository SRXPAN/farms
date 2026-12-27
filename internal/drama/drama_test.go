package drama

import (
	"testing"

	"farms/internal/editorial"
)

// Every role of every genre has its own step, so a new genre cannot be told flat by mistake.
func TestEveryGenreHasItsRhythm(t *testing.T) {
	for _, g := range editorial.Genres() {
		scenes := []string{}
		for _, r := range g.Roles {
			if roles[g.ID+"/"+r.ID] == "" && r.ID != "answer" {
				t.Errorf("%s/%s has no step", g.ID, r.ID)
			}
			scenes = append(scenes, r.ID, r.ID)
		}
		plan := Plan(g.ID, scenes, false)
		accents := 0
		for _, b := range plan {
			if b.Accent {
				accents++
			}
		}
		if plan[0].ID != Hook || plan[len(plan)-1].ID != Ending || accents > 2 {
			t.Errorf("%s: %+v", g.ID, plan)
		}
	}
	for _, b := range Plan("story", []string{"setup", "conflict", "climax", "resolution"}, true) {
		if b.RatePct > 0 || b.Accent {
			t.Errorf("a sober story is hurried: %+v", b)
		}
	}
	if Plan("", []string{""}, false) != nil {
		t.Error("an old story must stay as it was")
	}
}
