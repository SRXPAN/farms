package pipeline

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"farms/internal/db"
)

type part map[string]any

func scene(role, stance, text string, facts ...string) part {
	return part{"role": role, "stance": stance, "narration": text, "facts": facts, "link": "next thought", "visual": "city bridge at sunrise",
		"need": part{"kind": "illustration", "objects": []string{"city bridge"}, "similar": true}, "mood": "calm", "keywords": []string{}}
}

func bridgeScenes() []part {
	return []part{
		scene("event", "question", "Want to walk the GTA 6 map on a real bridge in Lantern before everyone else does?"),
		scene("source", "fact", "The city site of Lantern published the map tour notice, so this is a plan and not a rumour.", "F1"),
		scene("context", "fact", "You will notice the GTA 6 posters first, they hang near the Lantern river park beside the water.", "F2"),
		scene("effects", "fact", "Then head for the bridge itself, the place where the map tour really happens that morning.", "F1"),
		scene("unknown", "opinion", "Nobody says yet how many visitors will fit, so I would come early and bring some patience."),
		scene("answer", "fact", "So remember the bridge and the hours: the GTA 6 map tour opens from 09:00 to 12:00.", "F1"),
	}
}

func scriptReply(scenes []part) string {
	raw, _ := json.Marshal(part{"hook_text": "Walk the GTA 6 map on a bridge", "caption_text": "The GTA 6 map tour in Lantern opens on the bridge. Check the hours before you go.",
		"hashtags": []string{"#gta6"}, "scenes": scenes})
	return string(raw)
}

func ideas(titles ...string) string {
	var list []part
	for _, title := range titles {
		list = append(list, part{"genre": "news", "title": title, "hook": "Walk the map", "promise": "When does " + title + " start?",
			"answer": "The map tour opens from 09:00 to 12:00 on the bridge", "facts": []string{"F1"}, "benefit": "arrive at the right hour", "fit": 2})
	}
	raw, _ := json.Marshal(part{"concepts": list})
	return string(raw)
}

func remarks(list ...part) string {
	raw, _ := json.Marshal(part{"problems": append([]part{}, list...)})
	return string(raw)
}

// cleanShots answers every number of a contact sheet with the same tags.
func cleanShots(prompt string, tags ...string) string {
	var first, last int
	m := rangeRe.FindStringSubmatch(prompt)
	_, _ = fmt.Sscan(m[1], &first)
	_, _ = fmt.Sscan(m[2], &last)
	var shots []part
	for n := first; n <= last; n++ {
		shots = append(shots, part{"n": n, "tags": tags, "is_clean": true, "found": []string{}, "crop_ok": true, "related": true})
	}
	raw, _ := json.Marshal(part{"shots": shots})
	return string(raw)
}

// writerMock answers every prompt of the new route and counts the calls of each kind.
type writerMock struct {
	calls                      map[string]int
	idea, script, critic, mend func(call int) string
	final                      func(call int) string
	vision                     func(prompt string) string
	seen                       map[string]string
}

func (m *writerMock) reply(prompt string, _ int) string {
	for _, k := range []struct {
		name, sign string
		answer     func(int) string
	}{{"ideas", "You plan short vertical videos", m.idea}, {"script", "You write one short vertical video", m.script},
		{"critic", "You are a strict, independent editor", m.critic}, {"fix", "You fix marked parts", m.mend},
		{"final", "You are the final reviewer", m.final}} {
		if strings.HasPrefix(prompt, k.sign) {
			m.calls[k.name]++
			m.seen[k.name] = prompt
			return k.answer(m.calls[k.name])
		}
	}
	m.calls["vision"]++
	m.seen["vision"] = prompt
	return m.vision(prompt)
}

func newWriterMock() *writerMock {
	return &writerMock{calls: map[string]int{}, seen: map[string]string{},
		idea:   func(int) string { return ideas("Morning on the bridge", "Posters by the river", "Queue at noon") },
		script: func(int) string { return scriptReply(bridgeScenes()) },
		critic: func(int) string { return remarks() },
		final:  func(int) string { return remarks() },
		mend:   func(int) string { return `{"parts":[]}` },
		vision: func(p string) string { return cleanShots(p, "city", "bridge") }}
}

// textFarm has checked evidence and no footage at all.
func textFarm(t *testing.T, m *writerMock) *moneyFarm {
	t.Helper()
	f := evidenceFarm(t, "news", cityFacts, m.reply)
	if _, err := f.Store.Writer().Exec("DELETE FROM topic_shots"); err != nil {
		t.Fatal(err)
	}
	return f
}

// style sets how the videos of the brand are shown.
func (f *moneyFarm) style(t *testing.T, style string) {
	t.Helper()
	if _, err := f.Store.Writer().Exec(`INSERT INTO studio_brand_settings(brand_id,show_style,updated_at) SELECT id,?,'2026-01-01T00:00:00Z' FROM brands WHERE true
		ON CONFLICT(brand_id) DO UPDATE SET show_style=excluded.show_style`, style); err != nil {
		t.Fatal(err)
	}
}

func (f *moneyFarm) text(t *testing.T, id string) (db.VariantView, *StoryText) {
	t.Helper()
	v, err := f.Store.GetVariantView(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	text, err := ReadStoryText(context.Background(), f.Store, v)
	if err != nil || text == nil {
		t.Fatal(text, err)
	}
	return v, text
}

func (f *moneyFarm) approve(t *testing.T, id string) error {
	t.Helper()
	editor, err := OpenStory(context.Background(), f.Store, id)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := editor.Prepare(f.Root, editor.Edit)
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.renderEdit(context.Background(), "boot", plan)
	return err
}

func (f *moneyFarm) scouts(t *testing.T) int {
	t.Helper()
	topic, err := f.Store.GetTopic(context.Background(), f.topic.ID)
	if err != nil {
		t.Fatal(err)
	}
	return topic.ScoutRound
}

func spokenOf(t *testing.T, v db.VariantView) string {
	t.Helper()
	var sb topicStoryboard
	if err := json.Unmarshal([]byte(v.ScriptJSON), &sb); err != nil {
		t.Fatal(err)
	}
	return strings.Join(append(sb.narration(), sb.HookText, sb.CaptionText), "|")
}
