package staging

import (
	"slices"
	"strings"
	"testing"

	"farms/internal/direction"
)

var city = Evidence{
	Known: []string{"Рейс №7 у Ліхтарі", "Автобус №7 змінює маршрут 3 травня з 09:00 до 12:00.", "Парковку закриють о 08:00."},
	Facts: map[string]string{"f1": "Автобус №7 змінює маршрут 3 травня з 09:00 до 12:00.", "f2": "Парковку закриють о 08:00.",
		"f3": "Зупинка Ратуша стоїть за координатами 49.8419, 24.0315."},
	Quotes: []string{"Маршрут №7 тимчасово змінено через ремонт мосту."},
}

func lines(kinds ...string) []Line {
	out := make([]Line, len(kinds))
	for i, k := range kinds {
		out[i] = Line{Text: "Автобус іде іншою вулицею", Need: direction.Need{Kind: k}}
	}
	return out
}

func types(shows []*Show) string {
	var out []string
	for _, s := range shows {
		out = append(out, s.Type)
	}
	return strings.Join(out, " ")
}

func TestStyleFollowsOrderThenBrandThenGenre(t *testing.T) {
	for _, c := range [][4]string{{"host", "shots", "facts", "host"}, {"", "shots", "facts", "shots"}, {"auto", "auto", "myths", "host"},
		{"", "auto", "minidoc", "shots"}, {"", "", "news", "mixed"}, {"bogus", "", "facts", "mixed"}} {
		if got := Style(c[0], c[1], c[2]); got != c[3] {
			t.Errorf("Style(%v) = %s", c[:3], got)
		}
	}
}

func TestPlanByStyle(t *testing.T) {
	l := lines(direction.Illustration, direction.Event, direction.Host, direction.Illustration)
	for _, c := range []struct {
		o    Order
		want string
	}{
		{Order{Style: Shots, Host: true}, "shot shot shot shot"},
		{Order{Style: Mixed, Host: true}, "corner shot host corner"},
		{Order{Style: Mixed}, "shot shot shot shot"}, // a switched-off host stays off
		{Order{Style: Hosted, Host: true}, "host scheme host reaction"},
	} {
		if got := types(Plan(l, c.o, city)); got != c.want {
			t.Errorf("%+v: %s, want %s", c.o, got, c.want)
		}
	}
	l[1].Text = "Він іде інакше з 09:00 до 12:00."
	got := Plan(l, Order{Style: Hosted, Host: true}, city)
	if types(got) != "host scheme host reaction" || got[1].Graphic.Value != "09:00–12:00" || got[1].Graphic.Text != "Він іде інакше" || !got[1].NeedsHost() {
		t.Fatalf("%s %+v", types(got), got[1].Graphic)
	}
	own := &Show{Type: Host, Emotion: Humor, By: ByAuthor, Pose: "wave"}
	l[0].Offer = own
	if got := Plan(l, Order{Style: Shots, Sober: true}, city)[0]; got.Type != Host || got.Emotion != Humor || got.Pose != "wave" {
		t.Fatalf("the author was overruled: %+v", got)
	}
}

// Nine scenes of a host who stands the same way are one long picture.
func TestTheHostDoesNotStandStill(t *testing.T) {
	l := lines(slices.Repeat([]string{direction.Host}, 9)...)
	l[3].Text = "Ні." // nothing to write on a card
	o := Order{Style: Hosted, Host: true}
	got := Plan(l, o, city)
	if types(got) != "host scheme host reaction host scheme host reaction host" {
		t.Fatal(types(got))
	}
	if g := got[1].Graphic; g.Kind != Title || g.Text != "Автобус іде іншою вулицею" || got[3].Graphic != nil || !got[1].Must {
		t.Fatalf("%+v %+v", g, got[3])
	}
	before := types(got)
	if Vary(got, l, o, city); types(got) != before {
		t.Fatalf("a second pass has changed the plan: %s", types(got))
	}
	for i := range l { // a person may want exactly that
		l[i].Offer = &Show{Type: Host, Emotion: Neutral, By: ByAuthor}
	}
	if got := types(Plan(l, o, city)); strings.Trim(strings.ReplaceAll(got, Host, ""), " ") != "" {
		t.Fatal(got)
	}
	for line, want := range map[string]string{"Отже, важіль міняє шлях руки на силу.": "Важіль міняє шлях руки на силу", "Рейс о 17:45 скасували зранку.": "", "Так.": "",
		"Чому дошкою можна зрушити камінь?": "Чому дошкою можна зрушити камінь?"} {
		text := ""
		if g := Thought(line, direction.Host, city); g != nil {
			text = g.Text
		}
		if text != want {
			t.Errorf("%s: %q", line, text)
		}
	}
}

// The writer may offer a talk. It is kept only when two voices can say exactly the words of the scene.
func TestAnOfferedTalkNeedsTwoVoices(t *testing.T) {
	l := lines(direction.Host, direction.Host)
	l[1].Text = "Ти бачив борошно? Воно на тобі!"
	turns := []Turn{{"a", "Ти бачив борошно?"}, {"b", "Воно на тобі!"}}
	for name, c := range map[string]struct {
		talk  bool
		turns []Turn
		want  string
	}{
		"both can speak":    {true, turns, Dialogue},
		"one voice":         {false, turns, ""},
		"other words":       {true, []Turn{{"a", "Ти бачив цукор?"}, {"b", "Воно на тобі!"}}, ""},
		"one speaks alone":  {true, []Turn{{"a", "Ти бачив борошно?"}, {"a", "Воно на тобі!"}}, ""},
		"a third character": {true, []Turn{{"a", "Ти бачив борошно?"}, {"b", "Воно на"}, {"c", "тобі!"}}, ""},
		"nobody":            {true, nil, ""},
	} {
		l[1].Offer = &Show{Type: Dialogue, Turns: c.turns}
		got := Plan(l, Order{Style: Hosted, Host: true, Talk: c.talk}, city)[1]
		if (got.Type == Dialogue) != (c.want == Dialogue) || got.Type != Dialogue && got.Turns != nil || got.Check() != nil {
			t.Errorf("%s: %+v %v", name, got, got.Check())
		}
	}
}

func TestOnlyATalkHasAGuest(t *testing.T) {
	l := lines(direction.Host, direction.Host)
	l[1].Text = "Ти бачив борошно? Воно на тобі!"
	turns := []Turn{{"a", "Ти бачив борошно?"}, {"b", "Воно на тобі!"}}
	for _, c := range []struct {
		kind, guest, want string
		talk              bool
	}{{Dialogue, Twin, Twin, true}, {Dialogue, "../neko", "", true}, {Dialogue, Twin, "", false}, {Host, Twin, "", true}} {
		l[1].Offer = &Show{Type: c.kind, Turns: turns, Guest: c.guest}
		if got := Plan(l, Order{Style: Hosted, Host: true, Talk: c.talk}, city)[1]; got.Guest != c.want || got.Check() != nil {
			t.Errorf("%+v: %+v %v", c, got, got.Check())
		}
	}
	if (Show{Type: Dialogue, Emotion: Neutral, Turns: turns, Guest: "neko"}).Check() == nil {
		t.Error("an unknown guest was accepted")
	}
}

func TestWriterCannotSetWhatBelongsToTheCore(t *testing.T) {
	l := lines(direction.Host)
	l[0].Offer = &Show{Type: "exec", Emotion: "rm -rf", Pose: "../x", Must: true, Size: 900, Prop: "gun", Graphic: &Graphic{Kind: "svg", Text: "<script>"}}
	got := Plan(l, Order{Style: Mixed, Host: true}, city)[0]
	if err := got.Check(); err != nil || got.Type != Host || got.Emotion != Neutral || got.Pose != "" || got.Must || got.Size != 0 || got.Prop != "" || got.Graphic != nil {
		t.Fatalf("%v %+v", err, got)
	}
}

func TestCoverNeedsSomethingHonest(t *testing.T) {
	plain, number := lines(direction.Illustration)[0], Line{Text: "Парковку закриють о 08:00."}
	shot := &Show{Type: Shot, Emotion: Neutral}
	for _, c := range []struct {
		name string
		l    Line
		o    Order
		want string
	}{
		{"host explains", plain, Order{Style: Mixed, Host: true}, Host},
		{"scheme of a proven number", number, Order{Style: Mixed}, Scheme},
		{"nothing to draw", plain, Order{Style: Mixed}, ""},
		{"only footage was ordered", number, Order{Style: Shots, Host: true}, ""},
	} {
		got, ok := Cover(shot, c.l, c.o, city)
		if ok != (c.want != "") || ok && got.Type != c.want {
			t.Errorf("%s: %v %+v", c.name, ok, got)
		}
	}
	if _, ok := Cover(&Show{Type: Shot, Emotion: Neutral, By: ByAuthor}, number, Order{Style: Mixed, Host: true}, city); ok {
		t.Error("the choice of the author was replaced")
	}
}

func TestGraphicsNeedProof(t *testing.T) {
	item := func(label, value string) Item { return Item{Label: label, Value: value} }
	for _, c := range []struct {
		name string
		g    Graphic
		bad  string
	}{
		{"proven time", Graphic{Kind: Number, Value: "09:00–12:00", Text: "інший маршрут"}, ""},
		{"invented number", Graphic{Kind: Number, Value: "40", Unit: "%"}, "немає: 40"},
		{"invented number in a title", Graphic{Kind: Title, Text: "Усі 15 зупинок"}, "немає: 15"},
		{"values of the wrong names", Graphic{Kind: Timeline, Items: []Item{item("Парковку закриють", "08:00"), item("Парковку закриють", "09:00")}}, "не пов’язують"},
		{"timeline", Graphic{Kind: Timeline, Items: []Item{item("Парковку закриють", "08:00"), item("Автобус", "09:00")}}, ""},
		{"timeline out of order", Graphic{Kind: Timeline, Items: []Item{item("Автобус", "09:00"), item("Парковку закриють", "08:00")}}, "не за порядком"},
		{"quote of the source", Graphic{Kind: Quote, Text: "тимчасово змінено через ремонт мосту", From: "Міськрада"}, ""},
		{"invented quote", Graphic{Kind: Quote, Text: "Ми дуже раді", From: "Міськрада"}, "немає в джерелі"},
		{"own line", Graphic{Kind: Quote, Text: "іншою вулицею"}, ""},
		{"unknown stop", Graphic{Kind: Route, Items: []Item{item("Ратуша", ""), item("Космопорт", "")}}, "не пов’язують"},
		{"path", Graphic{Kind: Title, Text: `..\..\secret`}, "звичайний текст"},
		{"command", Graphic{Kind: Title, Text: "$(calc)"}, "звичайний текст"},
		{"drawing code", Graphic{Kind: Title, Text: "<svg onload=x>"}, "звичайний текст"},
		{"foreign shape", Graphic{Kind: Object, Shape: "../../x.png"}, "готовий силует"},
		{"long callout", Graphic{Kind: Object, Shape: "bus", Text: strings.Repeat("слово ", 11)}, "до 60"},
		{"one bar", Graphic{Kind: Bars, Items: []Item{item("a", "1")}}, "від 2 до 6"},
	} {
		out, err := c.g.Prove("Автобус іде іншою вулицею", "", city)
		if c.bad == "" && err != nil || c.bad != "" && (err == nil || !strings.Contains(err.Error(), c.bad)) {
			t.Errorf("%s: %v", c.name, err)
		}
		if err == nil && out.Label != "" {
			t.Errorf("%s: checked data got the label %q", c.name, out.Label)
		}
	}
}

func TestRouteWithoutCoordinatesIsAScheme(t *testing.T) {
	g := Graphic{Kind: Route, Items: []Item{{Label: "Ратуша", Lat: 1, Lon: 1}, {Label: "Автобус", Lat: 2, Lon: 2}}}
	out, err := g.Prove("", "", city)
	if err != nil || out.Label != direction.Scheme || out.Placed() || out.Items[0].Lat != 49.8419 || out.Items[1].Lat != 0 {
		t.Fatalf("%v %+v", err, out)
	}
	two := city
	two.Facts = map[string]string{"a": "Зупинка Ратуша: 49.8419, 24.0315.", "b": "Зупинка Вокзал: 49.8397, 23.9942."}
	g.Items = []Item{{Label: "Ратуша"}, {Label: "Вокзал"}}
	if out, err = g.Prove("", "", two); err != nil || !out.Placed() || out.Label != "" {
		t.Fatalf("%v %+v", err, out)
	}
}

func TestFictionKeepsItsOwnNumbersButSaysSo(t *testing.T) {
	g := Graphic{Kind: Number, Value: "300", Unit: "драконів"}
	if _, err := g.Prove("У місті жили 300 драконів", "", Evidence{}); err == nil {
		t.Fatal("a number without research was drawn as checked")
	}
	if out, err := g.Prove("У місті жили 300 драконів", "", Evidence{Fiction: true}); err != nil || out.Label != direction.Scheme {
		t.Fatalf("%v %+v", err, out)
	}
}

func TestDialogueTiesEveryWordToASpeaker(t *testing.T) {
	l := lines(direction.Host)
	turns := []Turn{{"a", "Автобус іде"}, {"b", "іншою вулицею"}}
	l[0].Offer = &Show{Type: Dialogue, Turns: turns}
	if got := Plan(l, Order{Style: Mixed, Host: true}, city)[0]; got.Type != Host || got.Turns != nil {
		t.Fatalf("a rule started a talk without a second voice: %+v", got)
	}
	l[0].Offer.By, l[0].Offer.Emotion = ByAuthor, Neutral
	if got := Plan(l, Order{Style: Mixed, Host: true}, city)[0]; got.Type != Dialogue || !got.NeedsHost() || got.Check() != nil {
		t.Fatalf("%+v", got)
	}
	if !Speaks(turns, l[0].Text) || Speaks([]Turn{{"a", "Автобус їде"}, {"b", "іншою вулицею"}}, l[0].Text) {
		t.Fatal("the turns must say exactly the text")
	}
	if err := (Show{Type: Dialogue, Emotion: Neutral, Turns: []Turn{{"a", "x"}, {"a", "y"}}}).Check(); err == nil {
		t.Fatal("one speaker is not a dialogue")
	}
}

func TestSeriousStoriesAreNotJokedAbout(t *testing.T) {
	if Sober("fun", "Die alte Strecke war lang, und das Wort war es auch") || !Sober("facts", "Im Krieg wurde die Brücke zerstört") || !Sober("facts", "How the war changed the city") {
		t.Fatal("a language was read as another one")
	}
	if !Sober("news", "") || !Sober("facts", "Унаслідок аварії загинули люди") || Sober("facts", "Рекордний ракетний двигун") {
		t.Fatal("wrong tone")
	}
	if got := Feel(Humor, "", true); got != Neutral {
		t.Fatal(got)
	}
	if got := Feel("", "epic", true); got != Serious {
		t.Fatal(got)
	}
	if got := Feel("", "epic", false); got != Shock {
		t.Fatal(got)
	}
}

func TestGesturesRest(t *testing.T) {
	var shows []*Show
	for range 6 {
		shows = append(shows, &Show{Type: Host, Emotion: Delight})
	}
	shows[5] = &Show{Type: Host, Emotion: Delight, Pose: "wave", By: ByAuthor}
	var poses []string
	for _, m := range Moves(shows, []float64{3, 3, 3, 3, 3, 3}) {
		poses = append(poses, m.Pose)
	}
	if !slices.Equal(poses, []string{"cheer", "idle", "idle", "cheer", "idle", "wave"}) {
		t.Fatal(poses)
	}
	if m := Moves([]*Show{{Type: Shot}, nil, {Type: Host, Emotion: Serious, Prop: Lens}}, []float64{1, 1, 4}); m[0].Pose != "" || m[2].Pose != "hold" || m[2].Hold != 4 {
		t.Fatalf("%+v", m)
	}
	for _, e := range Emotions {
		if a := ActOf(e); !slices.Contains(Poses, a.Pose) || a.Eyes == "" || a.Rest == "" {
			t.Errorf("%s: %+v", e, a)
		}
	}
}
