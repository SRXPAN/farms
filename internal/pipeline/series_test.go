package pipeline

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"farms/internal/staging"
	"farms/internal/verdict"
)

// film is a finished video of a brand: a line, a kind of scene, an emotion and a shot for every scene, 3 s each.
func film(id, hook string, rows ...[4]string) work {
	w := work{id: id, sb: topicStoryboard{AngleTitle: "Тема " + id, HookText: hook}}
	for i, r := range rows {
		show := &staging.Show{Type: r[1], Emotion: r[2]}
		kind, card, _ := strings.Cut(r[1], ":")
		if show.Type = kind; card != "" {
			show.Graphic = &staging.Graphic{Kind: card}
		}
		at := int64(i) * 3000
		w.sb.Scenes = append(w.sb.Scenes, storyScene{Narration: r[0], Show: show})
		w.m.Cuts = append(w.m.Cuts, renderCut{Shot: r[3], Scene: i + 1, Start: at, End: at + 3000})
		w.m.Stage = append(w.m.Stage, stageCut{Scene: i + 1, Start: at, End: at + 3000, Type: kind, Graphic: card, Emotion: r[2], Pose: "idle", Host: kind != "shot"})
	}
	return w
}

func tea(id string) work {
	return film(id, "Чому чай темніє взимку?",
		[4]string{"Чай у темній чашці завжди холоне швидше за каву.", "host", "curious", ""},
		[4]string{"Стара порцеляна тримає тепло майже двадцять хвилин.", "corner", "serious", "shot_cup"},
		[4]string{"Майстри гріли чашку окропом перед першою заваркою.", "host", "thinking", ""},
		[4]string{"Кришка зберігає аромат сушеного листя до вечора.", "corner", "neutral", "shot_lid"},
		[4]string{"Тому грій чашку, а потім заварюй улюблений чай.", "host", "delight", ""})
}

func ship(id string) work {
	return film(id, "Хто запалив перший маяк?",
		[4]string{"Моряки боялися скель біля нічного узбережжя.", "shot", "serious", "shot_rock"},
		[4]string{"Наглядач маяка щовечора піднімав дрова нагору.", "shot", "serious", "shot_wood"},
		[4]string{"Пізніше вогнище замінила олійна лампа з дзеркалом.", "scheme:number", "neutral", ""},
		[4]string{"Світло побачили кораблі за тридцять кілометрів.", "host", "delight", ""},
		[4]string{"Перший вогонь запалили самі рибалки селища.", "corner", "neutral", "shot_fire"})
}

func seen(list []SeriesMatch) (out []string) {
	for _, m := range list {
		out = append(out, m.Kind)
	}
	return out
}

func TestSeriesFindsASelfRepeat(t *testing.T) {
	now, old := ship("now"), tea("old")
	now.sb.Scenes[0].Narration = "Чай у темних чашках завжди холоне швидше за каву!" // other forms of the same words
	now.m.Cuts[1].Shot = "shot_lid"
	r := compareSeries(now, []work{old, ship("other")})
	if !slices.Contains(seen(r.Repeats), sameOpening) || r.Works != 2 || len(r.Habits) != 0 {
		t.Fatalf("%+v", r)
	}
	first := r.Repeats[slices.Index(seen(r.Repeats), sameOpening)]
	if first.With != (SeriesWork{ID: "old", Title: "Тема old", Scene: 1}) || first.Seen != 1 || first.Try == "" {
		t.Fatalf("%+v", first)
	}
	r = compareSeries(now, []work{old})
	shot := r.Repeats[slices.Index(seen(r.Repeats), sameShot)]
	if len(r.Repeats) != 2 || shot.Scene != 2 || shot.At != 3000 || shot.With.Scene != 4 || shot.With.At != 9000 {
		t.Fatalf("%+v", r.Repeats)
	}
	if r = compareSeries(ship("now"), []work{old}); len(r.Repeats) != 0 {
		t.Fatalf("two different videos: %+v", r.Repeats)
	}
	r = compareSeries(tea("now"), []work{old})
	for _, kind := range []string{samePromise, sameOpening, sameLine, sameEnding, sameShot, samePlan, sameMoves} {
		if !slices.Contains(seen(r.Repeats), kind) {
			t.Fatalf("%s is missing: %v", kind, seen(r.Repeats))
		}
	}
	for _, m := range r.Repeats {
		if m.Try == "" || m.With.ID != "old" || m.Scene == 0 {
			t.Fatalf("%+v", m)
		}
	}
}

// Four videos end with the same farewell and open with the same clip. That is the brand. The same order of scenes in
// all of them is not: nobody has chosen it.
func TestSeriesKeepsTheMarkOfTheBrand(t *testing.T) {
	texts := []string{"Равлик", "Дельфін", "Журавель", "Борсук"}
	var all []work
	for i, name := range texts {
		w := ship(name)
		w.sb.HookText = name + " і ніч"
		for n := range w.sb.Scenes {
			w.sb.Scenes[n].Narration = strings.Repeat(name, n+1) + " " + texts[(i+1)%4] + strings.Repeat("ка", i+n) + " робить " + strings.Repeat("щосьнове", i*5+n+1)
			w.m.Cuts[n].Shot = w.id + string(rune('a'+n))
		}
		w.m.Cuts[0].Shot, w.sb.Scenes[4].Narration = "shot_intro", "Бережіть себе, до завтра, ваш Ліхтар."
		all = append(all, w)
	}
	r := compareSeries(all[3], all[:3])
	if got := seen(r.Habits); !slices.Equal(got, []string{sameEnding, sameShot}) {
		t.Fatalf("habits %v, repeats %+v", got, r.Repeats)
	}
	if got := seen(r.Repeats); !slices.Equal(got, []string{samePlan}) {
		t.Fatalf("repeats %v", got)
	}
	for _, m := range r.Habits {
		if m.Try != "" || m.Seen != 3 {
			t.Fatalf("%+v", m)
		}
	}
	if r = compareSeries(all[3], all[1:3]); len(r.Habits) != 0 || !slices.Contains(seen(r.Repeats), sameEnding) {
		t.Fatalf("two videos do not make a habit: %+v", r)
	}
}

func TestSeriesOrderOfScenes(t *testing.T) {
	list := func(s string) (out []step) {
		for i, r := range s {
			out = append(out, step{i + 1, string(r)})
		}
		return out
	}
	for _, c := range []struct {
		a, b string
		same bool
	}{{"hchch", "hchch", true}, {"hchch", "hchcs", false}, {"hchchch", "hchshch", true}, {"hchchch", "hchchchs", true}, {"hchchch", "chchchs", false}, {"hc", "hc", false}} {
		if got := sameOrder(list(c.a), list(c.b), 5); got != c.same {
			t.Errorf("%s and %s: %v", c.a, c.b, got)
		}
	}
	host := film("a", "Перша історія маяка", [4]string{"А", "host", "neutral", ""}, [4]string{"Б", "host", "neutral", ""}, [4]string{"В", "host", "neutral", ""},
		[4]string{"Г", "host", "neutral", ""}, [4]string{"Ґ", "host", "neutral", ""})
	if r := compareSeries(host, []work{host}); slices.Contains(seen(r.Repeats), samePlan) {
		t.Fatal("a brand that is always told by its host has chosen it")
	}
}

// earlier puts a copy of a video into the history of a brand.
func (f *moneyFarm) earlier(t *testing.T, from, id, brand, script, at string) {
	t.Helper()
	w := f.Store.Writer()
	for _, q := range []string{
		`INSERT INTO source_clips(id,source_id,start_ms,end_ms,status,created_at,updated_at) SELECT 'clip_'||?2,c.source_id,c.end_ms+length(?2),c.end_ms+length(?2)+1000,c.status,c.created_at,c.updated_at
 FROM source_clips c JOIN variants v ON v.clip_id=c.id WHERE v.id=?1`,
		`INSERT INTO variants(id,clip_id,brand_id,recipe_id,language,script_json,render_manifest,status,qc_status,created_at,updated_at)
 SELECT ?2,'clip_'||?2,coalesce(nullif(?3,''),brand_id),recipe_id,language,coalesce(nullif(?4,''),script_json),render_manifest,'READY','PASSED',?5,?5 FROM variants WHERE id=?1`} {
		args := []any{from, id, brand, script, at}
		if strings.HasPrefix(q, "INSERT INTO source_clips") {
			args = args[:2]
		}
		if _, err := w.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
}

// The advice is in the stored decision, and neither the score nor the state follows it.
func TestSeriesIsOnlyAdvice(t *testing.T) {
	f := textFarm(t, newWriterMock())
	id := f.hosted(t, staging.Hosted)
	f.ownerAllows(t)
	if err := f.approve(t, id); err != nil {
		t.Fatal(err)
	}
	v, before, r := f.decided(t, id)
	if v.Status != "READY" || r.Series == nil || r.Series.Works != 0 || r.Series.Note == "" || len(r.Series.Repeats)+len(r.Series.Habits) != 0 {
		t.Fatalf("the first video: %s %+v", v.Status, r.Series)
	}
	if _, err := f.Store.Writer().Exec(`INSERT INTO brands(id,name,slug,niche,market_country,language,created_at,updated_at) SELECT 'brand_other','Інший','inshyi',niche,market_country,language,created_at,updated_at FROM brands LIMIT 1`); err != nil {
		t.Fatal(err)
	}
	f.earlier(t, id, "var_foreign", "brand_other", "", "2020-01-01T00:00:00.000Z")
	f.earlier(t, id, "var_later1", "", "", "2090-01-01T00:00:00.000Z")
	f.again(t, id)
	if _, _, r = f.decided(t, id); r.Series.Works != 0 || r.Series.Note == "" {
		t.Fatalf("another brand or a later video was compared: %+v", r.Series)
	}
	f.earlier(t, id, "var_damaged12", "", `{"scenes":[`, "2020-01-02T00:00:00.000Z")
	f.again(t, id)
	if _, _, r = f.decided(t, id); r.Series.Works != 0 || r.Series.Broken != 1 || r.Series.Note == "" {
		t.Fatalf("a damaged script: %+v", r.Series)
	}
	f.earlier(t, id, "var_same", "", "", "2020-01-03T00:00:00.000Z")
	f.again(t, id)
	v, after, r := f.decided(t, id)
	if r.Series.Works != 1 || r.Series.Broken != 1 || r.Series.Note != "" || !slices.Contains(seen(r.Series.Repeats), sameEnding) {
		t.Fatalf("%+v", r.Series)
	}
	for _, m := range r.Series.Repeats {
		if m.With.ID != "var_same" {
			t.Fatalf("%+v", m)
		}
	}
	if after.ID == before.ID || after.State != verdict.Ready || after.Score != before.Score || after.Checked != before.Checked || len(r.Findings) != 0 {
		t.Fatalf("the advice changed the decision: %+v", after)
	}
	view, err := OpenReview(context.Background(), f.Store, v)
	raw, _ := json.Marshal(view)
	if err != nil || view.Stale != "" || !strings.Contains(string(raw), `"series":{"works":1`) {
		t.Fatal(err, view.Stale, string(raw))
	}
}
