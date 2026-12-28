package pipeline

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"farms/internal/config"
	"farms/internal/db"
	"farms/internal/editorial"
	"farms/internal/rights"
	"farms/internal/staging"
)

const ownWords = "I bake bread at home every single morning before the city wakes up. The dough rests all night in a cold room. " +
	"Flour, water and salt are everything you need for it. I fold it four times and never hurry the yeast. " +
	"The oven has to be very hot from the first minute. A pan of water gives the steam for the crust. " +
	"After half an hour the kitchen smells like my childhood. Wait until the loaf is cool before you cut it. " +
	"Try it this weekend and tell me how it went."

// noModel is a farm of a person who has connected nothing.
func noModel(t *testing.T) *moneyFarm {
	t.Helper()
	f := newMoneyFarm(t, func(string, int) string { return "" })
	f.Config.LLMProvider, f.Config.LLMBaseURL, f.Config.LLMAPIKey, f.Config.LLMModel = "", "", "", ""
	f.LLM = nil // any call of a model is a crash
	t.Cleanup(func() {
		if len(f.prompts) != 0 {
			t.Errorf("a model was asked %d times", len(f.prompts))
		}
		if s := f.searches(t); len(s) != 0 {
			t.Error("footage was searched for on the internet", s)
		}
	})
	return f
}

func (f *moneyFarm) own(shots ...string) OwnText {
	return OwnText{TopicID: f.topic.ID, Title: "Bread at home", Text: ownWords, Shots: shots}
}

func (f *moneyFarm) write(t *testing.T, in OwnText) string {
	t.Helper()
	id, err := f.saveOwn(context.Background(), in)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func (f *moneyFarm) finish(t *testing.T, id string) error {
	t.Helper()
	ctx := context.Background()
	v, _ := f.board(t, id)
	if err := f.wakeOwn(ctx, v); err != nil {
		t.Fatal(err)
	}
	return f.renderOwn(ctx, "boot", id)
}

// The blocker of the release: a ready text became a video only after a model had been connected.
func TestOwnTextNeedsNoModel(t *testing.T) {
	f := noModel(t)
	if errs := f.Config.Validate(); len(errs) == 0 {
		t.Fatal("the farm of the test has a model")
	}
	id := f.write(t, f.own())
	v, sb := f.board(t, id)
	if !v.StoryboardHold || sb.Genre != editorial.Own || sb.Style != staging.Hosted || !IsOwnText(v.ScriptJSON) {
		t.Fatalf("%+v", sb)
	}
	if got := strings.Join(sb.narration(), " "); got != ownWords {
		t.Error("the words of the author were changed:", got)
	}
	if err := f.finish(t, id); err != nil {
		t.Fatal(err)
	}
	if v, _ = f.board(t, id); v.Status != "REVIEW_BUFFER" || v.VideoPath == nil {
		t.Error("a person has to see the first video before it goes anywhere:", v.Status, v.QCReport)
	}
}

func TestOwnClipsAreShownInOrder(t *testing.T) {
	f := noModel(t)
	lib := f.library(t, clip{name: "dough", ms: 14000}, clip{name: "oven", ms: 9000}, clip{name: "crust", ms: 3000}, clip{name: "loaf", ms: 12000})
	id := f.write(t, f.own(lib["dough"], lib["oven"], lib["crust"], lib["loaf"]))
	_, sb := f.board(t, id)
	var seen []string
	hosted := 0
	for _, sc := range sb.Scenes {
		if !sc.Show.NeedsShot() {
			hosted++
			continue
		}
		seen = append(append(seen, sc.Pick.Shot), sc.Pick.Spare...)
	}
	if want := []string{lib["dough"], lib["oven"], lib["crust"], lib["loaf"]}; strings.Join(seen, " ") != strings.Join(want, " ") {
		t.Errorf("clips %v instead of %v", seen, want)
	}
	if hosted == 0 || sb.Style != staging.Mixed {
		t.Error("the clips do not cover the text, so the host tells the rest", sb.Style)
	}
	if err := f.finish(t, id); err != nil {
		t.Fatal(err)
	}
}

// A double press, a restart and a changed text all belong to the same video.
func TestOwnTextMakesNoTwin(t *testing.T) {
	f := noModel(t)
	in := f.own()
	id := f.write(t, in)
	if again := f.write(t, in); again != id {
		t.Error("a second press made another video")
	}
	if err := f.finish(t, id); err != nil {
		t.Fatal(err)
	}
	before, _ := f.board(t, id)
	if again := f.write(t, in); again != id {
		t.Error("a finished video was made again")
	}
	if after, _ := f.board(t, id); after.UpdatedAt != before.UpdatedAt || after.VideoPath == nil {
		t.Error("the finished parts were thrown away")
	}
	in.VariantID, in.Text = id, strings.Replace(ownWords, "four times", "five times", 1)
	if again := f.write(t, in); again != id {
		t.Error("a change made another video")
	}
	v, sb := f.board(t, id)
	if v.VideoPath != nil || !v.StoryboardHold || !strings.Contains(strings.Join(sb.narration(), " "), "five times") {
		t.Error("the change was not taken", v.Status)
	}
	if _, err := f.Store.Writer().Exec("UPDATE variants SET status='FAILED',error_reason='x' WHERE id=?", id); err != nil {
		t.Fatal(err)
	}
	in.Text = ownWords
	if again := f.write(t, in); again != id {
		t.Error("a broken video was not repaired in place")
	}
	if err := f.finish(t, id); err != nil {
		t.Error(err)
	}
}

// Only the part that failed is repeated, and the reason is told in the words of the failure.
func TestOwnTextRetriesTheFailedPart(t *testing.T) {
	f := noModel(t)
	t.Setenv("PIPE_RENDER_LIMIT", "0")
	id := f.write(t, f.own())
	err := f.finish(t, id)
	if err == nil || strings.Contains(err.Error(), "Pipeline") {
		t.Fatal("the failure has no reason:", err)
	}
	voices := f.voices(t, id)
	t.Setenv("PIPE_RENDER_LIMIT", "")
	if err := f.finish(t, id); err != nil {
		t.Fatal(err)
	}
	if voices == "" || voices != f.voices(t, id) {
		t.Error("the voice was read again:", voices, f.voices(t, id))
	}
}

func TestOwnTextRefusals(t *testing.T) {
	f := noModel(t)
	ctx := context.Background()
	lib := f.library(t, clip{name: "short", ms: 2000}, clip{name: "stranger", ms: 9000, page: "https://youtu.be/a", terms: "x"})
	if err := f.Store.SetFootageGrant(ctx, lib["stranger"], &rights.Grant{Kind: rights.Denied}, regressNow); err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		change func(*OwnText)
		want   string
	}{
		"no title":    {func(o *OwnText) { o.Title = " " }, "назву"},
		"no text":     {func(o *OwnText) { o.Text = " \n" }, "голос"},
		"few words":   {func(o *OwnText) { o.Text = "Hello there." }, "закороткий"},
		"many words":  {func(o *OwnText) { o.Text = strings.Repeat("One more line of it. ", 90) }, "задовгий"},
		"lost clip":   {func(o *OwnText) { o.Shots = []string{"shot_gone"} }, "видалений"},
		"banned clip": {func(o *OwnText) { o.Shots = []string{lib["stranger"]} }, "заборонений"},
		"other tongue": {func(o *OwnText) {
			o.Text = strings.Repeat("Це текст українською, а канал англійський. ", 14)
		}, "мовою бренду"},
		"selling link": {func(o *OwnText) { o.Text += " Go to https://example.com now." }, "посилання"},
	} {
		in := f.own()
		c.change(&in)
		if id, err := f.saveOwn(ctx, in); err == nil || id != "" || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %q %v", name, id, err)
		}
	}
	if err := f.Store.SetHostStyle(ctx, f.topic.BrandID, db.HostStyle{SizePct: 38, Side: "left", PaceSec: 2.8, SubKeyColor: "#FFB020", ShowStyle: "auto"}, regressNow); err != nil {
		t.Fatal(err)
	}
	if _, err := f.saveOwn(ctx, f.own(lib["short"])); err == nil || !strings.Contains(err.Error(), "кліпів замало") {
		t.Error("nobody is left to tell the text:", err)
	}
}

// The euphemisms of the platforms are for a model. An author who writes «gun» means a gun.
func TestOwnWordsAreNotReplaced(t *testing.T) {
	f := noModel(t)
	in := f.own()
	in.Text += " My uncle calls the old mixer his suicide machine and a gun."
	_, sb := f.board(t, f.write(t, in))
	if got := strings.Join(sb.narration(), " "); got != in.Text {
		t.Error(got)
	}
}

func TestCutOwn(t *testing.T) {
	lines := []string{"a", "b", "c", "d", "e", "f"}
	sec := func(string) float64 { return 4 }
	shot := func(id string, ms int64) db.TopicShot { return db.TopicShot{ID: id, DurationMs: ms} }
	parts := cutOwn(lines, []db.TopicShot{shot("long", 60000)}, sec)
	if len(parts) != 1 || parts[0].sec != 24 {
		t.Errorf("one long clip carries the whole text: %+v", parts)
	}
	parts = cutOwn(lines, []db.TopicShot{shot("a", 20000), shot("b", 20000), shot("c", 20000)}, sec)
	if len(parts) != 3 || len(parts[2].clips) != 1 {
		t.Errorf("three clips share the text: %+v", parts)
	}
	if parts = cutOwn(lines, []db.TopicShot{shot("a", 3000), shot("b", 1000)}, sec); len(parts[0].clips) != 0 {
		t.Errorf("clips that are too short are not stretched: %+v", parts)
	}
	total := 0.0
	for _, p := range cutOwn(lines, nil, sec) {
		if total += p.sec; p.sec > ownHostSec {
			t.Errorf("the host stands still for %.0f s", p.sec)
		}
	}
	if total != 24 {
		t.Error("a sentence was lost")
	}
}

// A window killed in the middle of the montage leaves its lease behind. The next start must not wait for it, and a
// living owner in another process keeps the stage.
func TestKilledWindowFreesTheStage(t *testing.T) {
	f := noModel(t)
	ctx := context.Background()
	o := PassOptions{Root: f.Root, Config: f.Config, Store: f.Store, LockPath: filepath.Join(f.Root, "data", "factory.lock")}
	if err := os.MkdirAll(filepath.Dir(o.LockPath), 0o755); err != nil {
		t.Fatal(err)
	}
	lease := func() (*db.StageLease, error) {
		return f.Store.AcquireStageLease(ctx, o.LockPath, db.StageProduce, 2*time.Minute)
	}
	now := time.Now().UTC()
	if _, err := f.Store.Writer().Exec("INSERT INTO stage_leases(stage,owner_id,acquired_at,heartbeat_at,expires_at) VALUES('produce','pid-killed',?,?,?)",
		db.FormatTime(now), db.FormatTime(now), db.FormatTime(now.Add(2*time.Minute))); err != nil {
		t.Fatal(err)
	}
	if _, err := lease(); err == nil {
		t.Fatal("the lease of the killed window does not hold the stage")
	}
	if _, err := RecoverStartup(ctx, o); err != nil {
		t.Fatal(err)
	}
	live, err := lease()
	if err != nil {
		t.Fatal("the stage is still busy after a restart:", err)
	}
	defer live.Release()
	if _, err := RecoverStartup(ctx, o); err != nil {
		t.Fatal(err)
	}
	if list, err := f.Store.ListStageLeases(ctx, time.Now()); err != nil || !list[1].Active {
		t.Error("a living owner lost its stage", err)
	}
}

// The wizard promises that the words stay on this PC. A retry from another place must keep the promise.
func TestOwnWordsStayOnThisPC(t *testing.T) {
	root := t.TempDir()
	piper := filepath.Join(root, "tools", "models", "piper", piperNames["uk"]+".onnx")
	if err := os.MkdirAll(filepath.Dir(piper), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{piper, piper + ".json"} {
		if err := os.WriteFile(f, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	provider := func(setting, language, script, engine string) any {
		e := &Engine{Root: root, Config: config.Config{TTSProvider: setting}}
		return e.voiceAtHome(db.Variant{Language: language, ScriptJSON: script}).ttsPayload(db.StudioBrand{TTSEngine: engine}, true)["provider"]
	}
	const own, other = `{"genre":"own"}`, `{"genre":"facts"}`
	for _, c := range []struct{ setting, language, script, engine, want string }{
		{"auto", "uk-UA", own, "auto", "local"}, {"auto", "uk-UA", other, "auto", "auto"}, {"auto", "de-DE", own, "auto", "auto"},
		{"auto", "uk-UA", own, "edge", "edge"}, {"edge", "uk-UA", own, "auto", "edge"},
	} {
		if got := provider(c.setting, c.language, c.script, c.engine); got != c.want {
			t.Errorf("%+v: %v", c, got)
		}
	}
}
