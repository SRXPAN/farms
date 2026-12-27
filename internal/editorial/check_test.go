package editorial

import (
	"slices"
	"strings"
	"testing"
)

func problemsOf(s sample, change func(*Script), more func(*Rules)) []Problem {
	g, _ := Find(s.genre)
	script := s.script
	script.Scenes = slices.Clone(script.Scenes)
	change(&script)
	r := Rules{Genre: g, Report: s.report, Given: s.given}
	if more != nil {
		more(&r)
	}
	return Check(script, r)
}

// Every spoiled story is refused at the exact place, with a reason and a way out.
func TestSpoiledStories(t *testing.T) {
	byGenre := map[string]sample{}
	for _, s := range samples {
		byGenre[s.genre] = s
	}
	for _, c := range []struct {
		name, genre, code, scene, level string
		change                          func(*Script)
		more                            func(*Rules)
	}{
		{"invented number", "news", "number", "s4", Block, func(s *Script) {
			s.Scenes[3].Text = "Об’їзд Садовою вулицею забере 45 хвилин."
		}, nil},
		{"invented price in the caption", "news", "number", OfCaption, Block, func(s *Script) {
			s.Caption = "Ремонт мосту в Ліхтарі коштує 3 мільйони."
		}, nil},
		{"false cause", "news", "cause", "s4", Serious, func(s *Script) {
			s.Scenes[3].Text = "Сімка тимчасово піде Садовою вулицею через страйк водіїв."
		}, nil},
		{"another cause", "news", "cause", "s3", Serious, func(s *Script) {
			s.Scenes[2].Text = "Автобус змінить маршрут, бо міська рада економить пальне."
		}, nil},
		{"no evidence", "news", "no_fact", "s3", Serious, func(s *Script) { s.Scenes[2].Facts = nil }, nil},
		{"repeat", "facts", "repeat", "s2", Serious, func(s *Script) {
			s.Scenes[1].Text = "Навіщо восьминогу аж три серця, навіщо?"
		}, nil},
		{"empty scene", "news", "empty_scene", "s3", Serious, func(s *Script) { s.Scenes[2].Text = "Так і є." }, nil},
		{"filler", "news", "filler", "s3", Serious, func(s *Script) {
			s.Scenes[2].Text = "Але це ще не все, далі про міст цікавіше."
		}, nil},
		{"filler in English", "games", "filler", "s2", Serious, func(s *Script) { s.Scenes[1].Text = "Wait for it, this chase gets crazy behind the corner." }, nil},
		{"hook without an answer", "facts", "no_answer", "s3", Serious, func(s *Script) {
			s.Scenes[2].Text = "Природа вміє дивувати навіть учених морської станції."
		}, nil},
		{"question at the end", "myths", "no_answer", "s3", Serious, func(s *Script) { s.Scenes[2].Text = "So is the Great Wall visible from the Moon?" }, nil},
		{"foreign hook", "facts", "hook", OfHook, Serious, func(s *Script) { s.Hook = "Секрет давніх єгипетських пірамід" }, nil},
		{"link without an offer", "games", "cta", "s3", Block, func(s *Script) { s.Scenes[2].Text += " Link in bio." }, nil},
		{"call before the answer", "games", "cta", "s2", Serious, func(s *Script) { s.Scenes[1].Text += " Link in bio." }, func(r *Rules) { r.Sells = true }},
		{"two calls", "games", "cta", "s3", Serious, func(s *Script) { s.Scenes[2].Text += " Link in bio and subscribe for more." }, func(r *Rules) { r.Sells = true }},
		{"missing step", "news", "structure", OfStory, Serious, func(s *Script) { s.Scenes = slices.Delete(s.Scenes, 4, 5) }, nil},
		{"assumption told as a fact", "whatif", "assumption", "s1", Serious, func(s *Script) {
			s.Scenes[0].Text = "Місяць зникає сьогодні вночі, море відчуває це першим."
		}, nil},
		{"invention without its mark", "games", "fiction", "s2", Block, func(s *Script) { s.Scenes[1].Stance = Fiction }, nil},
		{"empty caption", "facts", "caption", OfCaption, Serious, func(s *Script) { s.Caption = "Вау!" }, nil},
	} {
		found := problemsOf(byGenre[c.genre], c.change, c.more)
		i := slices.IndexFunc(found, func(p Problem) bool { return p.Code == c.code && p.Scene == c.scene })
		if i < 0 {
			t.Errorf("%s: %+v", c.name, found)
			continue
		}
		if p := found[i]; p.Level != c.level || p.Why == "" || p.Fix == "" {
			t.Errorf("%s: %+v", c.name, p)
		}
	}
}

// Without research a number cannot be checked: the author is told, the video is not stopped.
// «В описі версії» is where a fact was read. A call sends the viewer to the description.
func TestDescriptionIsNotAlwaysACall(t *testing.T) {
	for text, call := range map[string]bool{
		"В описі версії перша функція названа прямо.": false,
		"Коли вона вийде, в описі поки не сказано.":   false,
		"Усі деталі шукай в описі":                    true,
		"Адреса музею в описі.":                       true,
		"Адреса музею в описі під відео":              true,
	} {
		if got := calls["link"].MatchString(text); got != call {
			t.Errorf("%q: call %v, want %v", text, got, call)
		}
	}
}

func TestNumbersWithoutResearch(t *testing.T) {
	r := Rules{Given: []string{"5 calm districts"}}
	if p := r.Numbers("s1", "All 5 districts are calm."); len(p) != 0 {
		t.Error(p)
	}
	if p := r.Numbers("s1", "It has 48 bridges."); len(p) != 1 || p[0].Level != Remark {
		t.Error(p)
	}
}

func TestIdeasAreCleanedAndRanked(t *testing.T) {
	allowed, err := Allowed(Auto, "news", "")
	if err != nil {
		t.Fatal(err)
	}
	r := Rules{Report: busFacts}
	good := Concept{Genre: "news", Title: "Автобус і міст", Hook: "Їдеш через міст?", Promise: "Коли автобус не їде?", Answer: "З 09:00 до 12:00", Facts: []string{"F1", "F1", "F9"}, Benefit: "вчасно знайти зупинку", Fit: 2}
	rich := good
	rich.Title, rich.Facts = "Садова замість мосту", []string{"F1", "F2", "F3"}
	used := rich
	used.Title = "Уже розказано"
	spoiled := []Concept{{Genre: "drama", Title: "a", Promise: "b", Answer: "міст", Facts: f("F1")}}
	for _, change := range []func(*Concept){
		func(c *Concept) { c.Answer = "За 45 хвилин" }, func(c *Concept) { c.Answer = "" }, func(c *Concept) { c.Facts = f("F9") }, func(c *Concept) { c.Promise = " " },
	} {
		c := good
		change(&c)
		spoiled = append(spoiled, c)
	}
	list := Clean(append(spoiled, good, used, rich), allowed, r)
	if len(list) != 3 || strings.Join(list[0].Facts, " ") != "F1" {
		t.Fatalf("%+v", list)
	}
	ranked := Rank(list, func(c Concept) float64 {
		if c.Title == used.Title {
			return 1
		}
		return 0
	})
	if ranked[0].Title != rich.Title || ranked[2].Title == ranked[0].Title || !strings.Contains(ranked[0].Reason, "F1, F2, F3") {
		t.Fatalf("%+v", ranked)
	}
	// Equal ideas keep the order of the writer: nothing measured means no invented winner.
	same := Rank([]Concept{{Title: "a"}, {Title: "b"}}, func(Concept) float64 { return 0 })
	if same[0].Title != "a" || same[0].Score != same[1].Score {
		t.Fatalf("%+v", same)
	}
}

func TestDonorTextStaysWithItsClip(t *testing.T) {
	const speech = "I think this bridge will close next year, honestly"
	if p := CheckDonor("Will this bridge close?", "The author thinks the bridge may close next year.", speech, true); len(p) != 0 {
		t.Error(p)
	}
	for want, c := range map[string][2]string{
		"opinion": {"Confirmed: the bridge closes", "The bridge closes next year."},
		"number":  {"The bridge closes in 2 weeks", "The bridge closes soon."},
		"hook":    {"Secret of ancient pyramids", "The author talks about the bridge."},
		"caption": {"Will this bridge close?", "Wow!"},
	} {
		if p := CheckDonor(c[0], c[1], speech, true); len(p) == 0 || p[0].Code != want {
			t.Errorf("%s: %+v", want, p)
		}
	}
	if p := CheckDonor("Міст закриють?", "Автор припускає, що міст закриють.", speech, false); len(p) != 0 {
		t.Error("another language is compared by words", p)
	}
}
