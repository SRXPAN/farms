package direction

import (
	"slices"
	"strings"
	"testing"
)

func TestOnlyGamesAskForGameplay(t *testing.T) {
	gamey := func(list []string) bool {
		s := strings.Join(list, "|")
		return strings.Contains(s, "gameplay") || strings.Contains(s, "trailer") || strings.Contains(s, "walkthrough")
	}
	for _, tc := range []struct {
		genre, topic string
		game         bool
	}{{"", "Титанік", false}, {"news", "Перекриття доріг у Ліхтарі", false}, {"news", "New GTA 6 trailer", false}, {"facts", "GTA 6", false},
		{"", "GTA 6", true}, {"games", "Titanic", true}, {"auto", "Найкращі ігри року", true}} {
		if got := IsGame(tc.genre, tc.topic); got != tc.game || gamey(Modifiers(got, 0)) != tc.game || gamey(Modifiers(got, 1)) != tc.game {
			t.Errorf("%+v: %v", tc, got)
		}
	}
	ship := Need{Kind: Illustration, Similar: true, Objects: []string{"ocean liner", "iceberg"}}
	bridge := Need{Kind: Event, Place: "Lantern", Objects: []string{"bridge"}}
	var all []string
	for round := range 3 {
		q := Queries("Титанік", []Wanted{{ship, "an ocean liner beside an iceberg"}, {bridge, "a closed bridge"}, {Need{Kind: Scheme}, "a map"}}, round)
		if len(q) != 2 || gamey(q) {
			t.Fatal(q)
		}
		all = append(all, q...)
	}
	if all[0] != "ocean liner" || all[1] != "Lantern bridge" || len(slices.Compact(slices.Sorted(slices.Values(all)))) != 4 {
		t.Fatal(all)
	}
}

// The best of three wrong shots is still wrong.
func TestRoadClosureRejectsBeachNightAndCar(t *testing.T) {
	visual := "a closed road with traffic barriers at night"
	need := Need{Kind: Illustration, Similar: true, Objects: []string{"traffic barrier", "closed road sign"}}
	shots := []Shot{{ID: "beach", Tags: []string{"beach", "ocean", "sunny"}, Ms: 4000}, {ID: "night", Tags: []string{"night", "city", "lights"}, Ms: 4000},
		{ID: "car", Tags: []string{"car", "driving", "road"}, Ms: 4000}}
	for _, scores := range [][]float64{{Unknown, Unknown, Unknown}, {0.16, 0.21, 0.225}} { // without the model and with it
		slot := Slot{Sec: 5, Fixed: -1}
		for i, sh := range shots {
			v := Judge(need, visual, sh, scores[i], false)
			if v.State != Reject || v.Reason == "" {
				t.Fatalf("%s %v: %+v", sh.ID, scores[i], v)
			}
			slot.Row = append(slot.Row, v)
		}
		if got := Cast([]Slot{slot}, []int64{4000, 4000, 4000}); got[0].Main != -1 || got[0].Have != 0 {
			t.Fatalf("%+v", got)
		}
	}
	if v := Judge(need, visual, Shot{Tags: []string{"barriers", "traffic", "street"}, Ms: 4000}, Unknown, false); v.State != Fits {
		t.Fatalf("%+v", v)
	}
}

func TestOneRuleForEveryShot(t *testing.T) {
	no := false
	need := Need{Kind: Illustration, Similar: true, Objects: []string{"stone bridge"}, Avoid: []string{"train"}}
	for _, tc := range []struct {
		name, state string
		shot        Shot
		score       float64
		chosen      bool
	}{
		{"named and alike", Fits, Shot{Tags: []string{"stone", "bridge"}, Ms: 3000}, 0.24, false},
		{"alike without tags", Fits, Shot{Tags: []string{"river"}, Ms: 3000}, 0.28, false},
		{"middle score, silent tags", Doubt, Shot{Tags: []string{"river"}, Ms: 3000}, 0.25, false},
		{"a small object", Doubt, Shot{Tags: []string{"stone bridge"}, Ms: 3000}, 0.20, false},
		{"wrong tags of an old shot", Reject, Shot{Tags: []string{"stone bridge"}, Ms: 3000}, 0, false},
		{"no model, half a name", Doubt, Shot{Tags: []string{"bridge"}, Ms: 3000}, Unknown, false},
		{"forbidden", Reject, Shot{Tags: []string{"bridge", "train"}, Ms: 3000}, 0.4, false},
		{"short", Reject, Shot{Tags: []string{"stone bridge"}, Ms: 700}, 0.4, false},
		{"webcam at the end", Reject, Shot{Tags: []string{"stone bridge"}, Ms: 3000, Found: []string{"webcam"}}, 0.4, false},
		{"captions by OCR", Reject, Shot{Tags: []string{"stone bridge"}, Ms: 3000, Text: "captions"}, 0.4, false},
		{"bad crop", Reject, Shot{Tags: []string{"stone bridge"}, Ms: 3000, Crop: &no}, 0.4, false},
		{"unknown rights", Reject, Shot{Tags: []string{"stone bridge"}, Ms: 3000, Rights: "права невідомі"}, 0.4, false},
		{"the author knows better", Fits, Shot{Tags: []string{"river"}, Ms: 700}, 0.1, true},
		{"but not about rights", Reject, Shot{Ms: 3000, Rights: "права невідомі"}, 0.4, true},
		{"nor about a webcam", Reject, Shot{Ms: 3000, Found: []string{"webcam"}}, 0.4, true},
	} {
		if v := Judge(need, "an old stone bridge", tc.shot, tc.score, tc.chosen); v.State != tc.state || v.Reason == "" {
			t.Errorf("%s: %+v", tc.name, v)
		}
	}
	// A bridge of another town is never the bridge of the news.
	event := Complete(nil, Line{Role: "event", Stance: "fact", Visual: "a closed bridge over a river", Facts: 1}, "news")
	if v := Judge(event, "", Shot{Tags: []string{"closed", "bridge"}, Ms: 3000}, 0.4, false); event.Kind != Event || v.State != Reject {
		t.Fatalf("%+v %+v", event, v)
	}
	// A source that names the place is still only a hint for a person.
	event.Place = "Lantern"
	if v := Judge(event, "", Shot{Title: "Repair of the bridge in Lantern", Tags: []string{"closed", "bridge"}, Ms: 3000}, 0.4, false); v.State != Doubt {
		t.Fatalf("%+v", v)
	}
}

func TestNeedsAndLabels(t *testing.T) {
	n := Complete(&Need{Kind: "movie", Objects: []string{" Ferry ", "ferry", ""}}, Line{Stance: "metaphor", Visual: "x"}, "facts")
	if n.Kind != Illustration || !n.Similar || !slices.Equal(n.Objects, []string{"ferry"}) {
		t.Fatalf("%+v", n)
	}
	if n = Complete(nil, Line{Visual: "Close view of an empty city bridge at sunrise"}, "facts"); !slices.Equal(n.Objects, []string{"empty city bridge"}) {
		t.Fatalf("%+v", n)
	}
	for _, tc := range []struct{ kind, genre, year, label, text string }{
		{Event, "news", "", Illustration, "Ілюстрація"}, {Illustration, "facts", "1912", "", ""}, {Archive, "facts", "1912", Archive, "Архів, 1912"},
		{Illustration, "news", "2019", Archive, "Архів, 2019"}, {Reconstruction, "story", "", Reconstruction, "Реконструкція"},
	} {
		label := Label(Need{Kind: tc.kind}, tc.genre, tc.year)
		if label != tc.label || LabelText(label, "uk-UA", tc.year) != tc.text {
			t.Errorf("%+v: %q %q", tc, label, LabelText(label, "uk-UA", tc.year))
		}
	}
	if Year("2 April 1912") != "1912" || Year("2019-05-01 10:00") != "2019" || Year("unknown") != "" || LabelText(Archive, "it", "") != "Archive" {
		t.Fatal("years or languages")
	}
}

func fits(ranks ...float64) (row []Verdict) {
	for _, r := range ranks {
		v := Verdict{State: Fits, Rank: r}
		if r == 0 {
			v.State = Reject
		}
		row = append(row, v)
	}
	return row
}

func TestCastFillsScenesBeforeItPolishes(t *testing.T) {
	ms := []int64{4000, 3000, 2000, 2000}
	// The first scene could take any shot, the second has only one.
	got := Cast([]Slot{{4, -1, fits(1.5, 1.2, 1.1, 0)}, {4, -1, fits(1.3, 0, 0, 0)}}, ms)
	if got[1].Main != 0 || got[0].Main != 1 || !slices.Equal(got[0].Spare, []int{2}) || got[0].Have != 5 || got[1].Have != 4 {
		t.Fatalf("%+v", got)
	}
	// The choice of the author stays, a tiny gain moves nothing, a clear one does.
	if got = Cast([]Slot{{1, 2, fits(1.5, 1, 1, 1)}, {1, -1, fits(1.5, 1.49, 1, 1)}}, ms); got[0].Main != 2 || got[1].Main != 0 {
		t.Fatalf("%+v", got)
	}
	seen := map[int]bool{}
	for _, p := range Cast([]Slot{{9, -1, fits(1, 1, 1, 1)}, {9, -1, fits(1, 1, 1, 1)}}, ms) {
		for _, j := range append(p.Spare, p.Main) {
			if seen[j] {
				t.Fatal("one shot in two scenes")
			}
			seen[j] = true
		}
	}
	if len(seen) != 4 {
		t.Fatal(seen)
	}
}

// Twenty shots of an artificial library: 56.5 s may be used, 35.2 s were never shown, the video needs 71 s.
func TestExactShortage(t *testing.T) {
	s := Count(71, 56.5, 35.2)
	if s.ShortClean != 14.5 || s.ShortFresh != 35.8 || s.ToReserve != 50 {
		t.Fatalf("%+v", s)
	}
	if s = Count(20, 60, 60); s.ShortClean != 0 || s.ShortFresh != 0 || s.ToReserve != 0 {
		t.Fatalf("%+v", s)
	}
}
