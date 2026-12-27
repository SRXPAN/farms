package pipeline

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"farms/internal/db"
	"farms/internal/editorial"
	"farms/internal/llm"
	"farms/internal/monetize"
)

// A text can be read before any footage exists, and the search after its approval changes no word of it.
func TestTextComesBeforeFootage(t *testing.T) {
	ctx := context.Background()
	m := newWriterMock()
	var early int
	var f *moneyFarm
	// Two facts are half a minute, and the opening may be a few words long.
	m.script = func(int) string {
		return scriptReply([]part{scene("event", "question", "Walk the GTA 6 map for real?"),
			scene("source", "fact", "The city site of Lantern published the notice about the map tour.", "F1"),
			scene("context", "fact", "GTA 6 posters already hang near the Lantern river park beside the water.", "F2"),
			scene("effects", "fact", "From there head for the bridge, the place where the tour happens.", "F1"),
			scene("unknown", "opinion", "Nobody says yet how many visitors will fit, so I would come early."),
			scene("answer", "fact", "Remember: the GTA 6 map tour on the bridge opens from 09:00 to 12:00.", "F1")})
	}
	m.critic = func(int) string { early = f.scouts(t); return remarks() }
	f = textFarm(t, m)
	gen, sum, err := f.makeOrder(ctx, "boot", f.topic.ID, StoryOrder{Genre: editorial.Auto, Preset: editorial.ByContent, Hold: true})
	if err != nil || len(gen.Created) != 1 || sum.VariantsRendered != 0 {
		t.Fatal(gen, sum, err)
	}
	id := gen.Created[0]
	v, text := f.text(t, id)
	if early != 0 || f.scouts(t) != 0 || m.calls["vision"] != 0 {
		t.Fatalf("footage was searched for a text: %d %v", f.scouts(t), m.calls)
	}
	if !v.StoryboardHold || !text.TextOnly || text.Approved || text.Genre != "news" || text.Review.Critic == "" || text.Review.Calls != 3 || !text.Led || strings.Contains(v.ScriptJSON, "shot") {
		t.Fatalf("%+v %s", text, v.ScriptJSON)
	}
	if s := text.Scenes[5]; s.ID != "s6" || s.Role != "Відповідь" || s.Sec <= 0 || s.Visual == "" || s.Link == "" || !slices.Equal(s.Facts, []string{"F1"}) {
		t.Fatalf("%+v", s)
	}
	// The daily pass leaves an unread text alone.
	if _, err := f.RunOnce(ctx, "boot", false); err != nil {
		t.Fatal(err)
	}
	words := spokenOf(t, v)
	if err := f.approve(t, id); err != nil {
		t.Fatal(err)
	}
	v, text = f.text(t, id)
	if spokenOf(t, v) != words || m.calls["ideas"]+m.calls["script"]+m.calls["critic"]+m.calls["fix"] != 3 {
		t.Fatalf("the search rewrote the text: %v", m.calls)
	}
	if v.Status != "REVIEW_BUFFER" || v.PubID != "" || !text.Approved || text.TextOnly || f.scouts(t) == 0 {
		t.Fatalf("%s %+v", v.Status, text)
	}
	var sb topicStoryboard
	if err := json.Unmarshal([]byte(v.ScriptJSON), &sb); err != nil || len(sb.ShotIDs) != len(sb.Scenes) {
		t.Fatal(err)
	}
	for _, shot := range sb.ShotIDs {
		if s, err := f.Store.GetTopicShot(ctx, shot); err != nil || s.TopicID != f.topic.ID {
			t.Fatal("an invented shot", shot, err)
		}
	}
}

// A failed search keeps the approved text: the same order takes it again instead of a second one.
func TestRestartUsesTheWrittenText(t *testing.T) {
	ctx := context.Background()
	m := newWriterMock()
	f := textFarm(t, m)
	order := StoryOrder{Genre: "news", Preset: monetize.Short40}
	t.Setenv("PIPE_SCOUT_EMPTY", "1")
	gen, _, err := f.makeOrder(ctx, "boot", f.topic.ID, order)
	if err == nil || len(gen.Created) != 1 {
		t.Fatal(gen, err)
	}
	v, text := f.text(t, gen.Created[0])
	if !text.Approved || !text.TextOnly || !v.StoryboardHold || !strings.Contains(v.ErrorReason, "текст готовий і збережений") {
		t.Fatalf("%+v %q", text, v.ErrorReason)
	}
	t.Setenv("PIPE_SCOUT_EMPTY", "")
	before := m.calls["ideas"] + m.calls["script"]
	again, sum, err := f.makeOrder(ctx, "boot", f.topic.ID, order)
	if err != nil || !slices.Equal(again.Created, gen.Created) || sum.VariantsRendered != 1 || sum.PublicationsExported != 0 || m.calls["ideas"]+m.calls["script"] != before {
		t.Fatalf("%v %+v %v %v", again, sum, m.calls, err)
	}
	angles, err := f.Store.ListTopicAngles(ctx, f.topic.ID)
	if v, _ := f.text(t, gen.Created[0]); err != nil || len(angles) != 1 || v.Status != "REVIEW_BUFFER" || v.ErrorReason != "" {
		t.Fatal("the angle is spent twice", len(angles), v.Status, err)
	}
}

// One request for ideas serves a whole order, repeated ideas are dropped, and one approval is for one text.
func TestSeveralTextsOfOneOrder(t *testing.T) {
	ctx := context.Background()
	m := newWriterMock()
	m.idea = func(int) string {
		return ideas("Morning on the bridge", "Morning on the bridge", "Posters by the river", "Queue at noon")
	}
	f := textFarm(t, m)
	gen, _, err := f.makeOrder(ctx, "boot", f.topic.ID, StoryOrder{Genre: "news", Preset: monetize.Short40, Count: 3, Hold: true})
	if err != nil || len(gen.Created) != 3 || m.calls["ideas"] != 1 || m.calls["script"] != 3 {
		t.Fatal(gen, m.calls, err)
	}
	titles := map[string]bool{}
	for _, id := range gen.Created {
		v, _ := f.text(t, id)
		var sb topicStoryboard
		_ = json.Unmarshal([]byte(v.ScriptJSON), &sb)
		titles[sb.AngleTitle] = true
	}
	if len(titles) != 3 {
		t.Fatal("two texts about the same", titles)
	}
	if err := f.approve(t, gen.Created[1]); err != nil {
		t.Fatal(err)
	}
	for i, id := range gen.Created {
		if v, text := f.text(t, id); (i == 1) == v.StoryboardHold || (i == 1) != text.Approved {
			t.Fatalf("%d: %+v", i, text)
		}
	}
}

func TestEditorFixesOnlyMarkedParts(t *testing.T) {
	ctx := context.Background()
	m := newWriterMock()
	const better = "By the river park the GTA 6 posters show the way, so you cannot miss the tour in Lantern."
	m.script = func(int) string {
		s := bridgeScenes()
		s[2]["narration"] = "But that's not all, keep watching, here comes the best part of this amazing Lantern story."
		return scriptReply(s)
	}
	m.mend = func(call int) string {
		if call == 1 { // an answer that touches another part is refused
			return `{"parts":[{"id":"s3","text":"` + better + `","facts":["F2"],"stance":"fact"},{"id":"s1","text":"Changed in silence"}]}`
		}
		return `{"parts":[{"id":"s3","text":"` + better + `","facts":["F2"],"stance":"fact"}]}`
	}
	f := textFarm(t, m)
	gen, sum, err := f.makeOrder(ctx, "boot", f.topic.ID, StoryOrder{Genre: "news", Preset: monetize.Short40})
	if err != nil || sum.VariantsRendered != 1 {
		t.Fatal(sum, err)
	}
	v, text := f.text(t, gen.Created[0])
	if len(text.Review.Fixes) != 1 || len(text.Review.Problems) != 0 || m.calls["fix"] != 2 || m.calls["critic"] != 1 {
		t.Fatalf("%+v %v", text.Review, m.calls)
	}
	if fix := text.Review.Fixes[0]; fix.Scene != "s3" || fix.Code != "filler" || fix.After != better || !strings.Contains(fix.Before, "not all") || fix.Why == "" {
		t.Fatalf("%+v", fix)
	}
	if !strings.Contains(spokenOf(t, v), bridgeScenes()[0]["narration"].(string)) {
		t.Fatal("an unmarked scene was rewritten")
	}
}

// Two failed fixes are the limit. The text stays for its author even in the automatic mode.
func TestUnfixedTextWaitsForItsAuthor(t *testing.T) {
	ctx := context.Background()
	m := newWriterMock()
	m.critic = func(int) string {
		return remarks(part{"code": "weak_transition", "scene": "s4", "why": "Незрозуміло, чому саме міст", "fix": "Поясни зв’язок парку й мосту", "level": "must"})
	}
	m.mend = func(call int) string {
		return fmt.Sprintf(`{"parts":[{"id":"s4","text":"%s cross the park and reach the bridge, the place where the map tour happens that morning.","facts":["F1"],"stance":"fact"}]}`, []string{"Next", "Then"}[call%2])
	}
	f := textFarm(t, m)
	gen, sum, err := f.makeOrder(ctx, "boot", f.topic.ID, StoryOrder{Genre: "news", Preset: monetize.Short40})
	if err != nil || len(gen.Created) != 1 || sum.VariantsRendered != 0 || len(sum.Warnings) == 0 {
		t.Fatal(gen, sum, err)
	}
	v, text := f.text(t, gen.Created[0])
	if !v.StoryboardHold || text.Approved || len(text.Review.Fixes) != maxFixes || len(text.Review.Problems) != 1 || text.Review.Problems[0].By != "critic" || f.scouts(t) != 0 {
		t.Fatalf("%+v %v", text.Review, m.calls)
	}
	// The schedule does not pile up more unread texts.
	topic := f.topic
	topic.Genre = "news"
	if _, err := f.Store.Writer().Exec("UPDATE variant_editorial SET order_key=?", (StoryOrder{Genre: "news"}).key(topic.ID)); err != nil {
		t.Fatal(err)
	}
	before := len(f.prompts)
	if ran, err := f.autoStory(ctx, "boot", topic, db.AutoTopic{ID: topic.ID, Min: 6}); ran || err != nil || len(f.prompts) != before {
		t.Fatal(ran, err)
	}
	// The author decides: a serious remark does not stop a person.
	if err := f.approve(t, gen.Created[0]); err != nil {
		t.Fatal(err)
	}
}

// Without a local critic nobody has read the text, so it is never sent on by itself.
func TestNoCriticMeansNoAutomation(t *testing.T) {
	m := newWriterMock()
	var f *moneyFarm
	m.script = func(int) string {
		cloud := f.Config
		cloud.LLMBaseURL = "https://models.example.org/v1"
		f.LLM = llm.NewClient(cloud, f.Cache, nil)
		return scriptReply(bridgeScenes())
	}
	f = textFarm(t, m)
	gen, sum, err := f.makeOrder(context.Background(), "boot", f.topic.ID, StoryOrder{Genre: "news", Preset: monetize.Short40})
	if err != nil || len(gen.Created) != 1 || sum.VariantsRendered != 0 || m.calls["critic"] != 0 {
		t.Fatal(gen, sum, m.calls, err)
	}
	if _, text := f.text(t, gen.Created[0]); text.Approved || !strings.Contains(text.Review.Note, "локальну модель не налаштовано") {
		t.Fatalf("%+v", text.Review)
	}
}

func TestImpossibleOrdersCostNothing(t *testing.T) {
	ctx := context.Background()
	m := newWriterMock()
	f := textFarm(t, m)
	for _, o := range []StoryOrder{{Genre: "news", Preset: monetize.Rewards70}, {Genre: "drama"}, {Genre: "news", Preset: monetize.Rewards70, Hold: true}} {
		if gen, _, err := f.makeOrder(ctx, "boot", f.topic.ID, o); err == nil || len(gen.Created) != 0 {
			t.Fatal(o, gen)
		} else if o.Genre == "news" && !strings.Contains(err.Error(), "замало фактів") {
			t.Fatal(err)
		}
	}
	bare, err := f.Store.CreateTopic(ctx, "brand_en", "Night city", nil, regressNow)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.makeOrder(ctx, "boot", bare.ID, StoryOrder{Genre: "investigation"}); err == nil {
		t.Fatal("an investigation without sources")
	}
	if CheckOrder(ctx, f.Store, bare.ID, StoryOrder{Genre: "minidoc"}) == nil || CheckOrder(ctx, f.Store, "", StoryOrder{Preset: editorial.ByContent}) == nil ||
		CheckOrder(ctx, f.Store, f.topic.ID, StoryOrder{Genre: "news", Preset: editorial.ByContent}) != nil {
		t.Fatal("the quick check disagrees with the writer")
	}
	if len(f.prompts) != 0 {
		t.Fatal(m.calls)
	}
}

func TestAuthorEditsATextWithoutFootage(t *testing.T) {
	ctx := context.Background()
	m := newWriterMock()
	m.critic = func(int) string {
		return remarks(part{"code": "unnatural", "scene": "s5", "why": "Звучить книжно", "fix": "Скажи коротше своїми словами", "level": "note"},
			part{"code": "unnatural", "scene": "s2", "why": "Звучить сухо", "fix": "Почни з міста Lantern", "level": "note"})
	}
	f := textFarm(t, m)
	gen, _, err := f.makeOrder(ctx, "boot", f.topic.ID, StoryOrder{Genre: "news", Preset: monetize.Short40, Hold: true})
	if err != nil {
		t.Fatal(err)
	}
	id := gen.Created[0]
	first, _ := f.text(t, id)
	stale, err := OpenStory(ctx, f.Store, id)
	if err != nil {
		t.Fatal(err)
	}
	write := func(scene int, line string) RenderPlan {
		t.Helper()
		editor, err := OpenStory(ctx, f.Store, id)
		if err != nil {
			t.Fatal(err)
		}
		edit := editor.Edit
		edit.Scenes[scene].Narration = line
		plan, err := editor.Prepare(f.Root, edit)
		if err != nil {
			t.Fatal(err)
		}
		if err := plan.SaveDraft(ctx, f.Store, regressNow.Add(1)); err != nil {
			t.Fatal(err)
		}
		return plan
	}
	// An invented number may stay in a draft, but nobody can approve it.
	write(4, "Nobody says yet how it works, but 700 visitors will fit, so come early and bring some patience.")
	_, text := f.text(t, id)
	if !text.Blocked || !text.Restore || len(text.Review.Problems) != 2 || text.Review.Problems[1].Scene != "s2" {
		t.Fatalf("%+v", text.Review.Problems)
	}
	if err := f.approve(t, id); err == nil || !strings.Contains(err.Error(), "700") || f.scouts(t) != 0 {
		t.Fatal("an invented number was approved", err)
	}
	if plan, err := stale.Prepare(f.Root, stale.Edit); err != nil {
		t.Fatal(err)
	} else if err := plan.SaveDraft(ctx, f.Store, regressNow); err == nil {
		t.Fatal("a stale edit replaced a newer text")
	}
	if err := RestoreScript(ctx, f.Store, f.Root, id, "stale", regressNow); !errors.Is(err, ErrScriptChanged) {
		t.Fatal(err)
	}
	v, _ := f.text(t, id)
	if err := RestoreScript(ctx, f.Store, f.Root, id, DraftRevision(v), regressNow.Add(2)); err != nil {
		t.Fatal(err)
	}
	v, text = f.text(t, id)
	if v.ScriptJSON != first.ScriptJSON || text.Restore || text.Blocked {
		t.Fatalf("%+v", text)
	}
	// The cause nobody named, then a line marked as an opinion.
	write(3, "Then head for the bridge itself, the tour moved there because the city council saves money.")
	if _, text = f.text(t, id); text.Blocked || !slices.ContainsFunc(text.Review.Problems, func(p editorial.Problem) bool { return p.Code == "cause" && p.Scene == "s4" }) {
		t.Fatalf("%+v", text.Review.Problems)
	}
	// The source took its words back: the draft stays, the voice is not paid for.
	f.setArticle(t, "GTA 6 map tour in Lantern is moved to the park near the river.", regressNow.AddDate(0, 0, 3))
	f.Now = func() time.Time { return regressNow.AddDate(0, 0, 3) }
	if err := f.approve(t, id); err == nil {
		t.Fatal("outdated evidence was approved")
	}
	if v, _ := f.text(t, id); !v.StoryboardHold || f.scouts(t) != 0 {
		t.Fatal(v.Status)
	}
}
