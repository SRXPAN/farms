package pipeline

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"farms/internal/config"
	"farms/internal/db"
	"farms/internal/speech"
	"farms/internal/staging"
)

func busStory(genre string) topicStoryboard {
	return topicStoryboard{Genre: genre, Scenes: []storyScene{
		{Role: "riddle", Narration: "Автобус №7 не ходить з 09:00 до 12:00."},
		{Role: "why", Narration: "Міст ремонтують."},
		{Role: "fact", Narration: "Пишіть у коментарях."},
	}}
}

func keysOf(p voicePlan) (out []string) {
	for _, l := range p.Lines {
		out = append(out, l.Key)
	}
	return out
}

// The plan follows the role of a scene and names a recording by everything the voice depends on, so a change
// repeats exactly the lines it touches.
func TestVoicePlan(t *testing.T) {
	e := &Engine{Root: t.TempDir(), Config: config.Config{TTSProvider: "local"}}
	brand := db.Brand{ID: "b", Language: "uk-UA", VoiceID: "uk-UA-PolinaNeural"}
	studio, style := db.DefaultStudioBrand(), db.DefaultSpeechStyle()
	at := func(sb topicStoryboard, st db.StudioBrand, sp db.SpeechStyle, rate int) voicePlan {
		p := e.planVoice(brand, sb, st, sp, true)
		p.at(rate)
		return p
	}
	p := at(busStory("facts"), studio, style, 0)
	if p.Mode != voiceLines || len(p.Lines) != 3 || p.Lines[0].Rate != 5 || p.Lines[0].PauseMs != 150 || p.Lines[2].Rate != -2 || p.Lines[2].PauseMs != 400 {
		t.Fatalf("%+v", p.Lines)
	}
	if say := speech.Say(p.Lines[0].Tokens); !strings.Contains(say, "сьомий") && !strings.Contains(say, "сім") || strings.ContainsAny(say, "0123456789№") {
		t.Fatal(say)
	}
	first := keysOf(p)
	if !slices.Equal(first, keysOf(at(busStory("facts"), studio, style, 0))) {
		t.Fatal("the same request must have the same keys")
	}

	dict := style
	dict.Pronunciation = []speech.Entry{{Word: "Міст", Say: "мо́ст"}}
	if got := keysOf(at(busStory("facts"), studio, dict, 0)); got[0] != first[0] || got[1] == first[1] || got[2] != first[2] {
		t.Fatal("the dictionary must repeat only the line with its word")
	}
	if got := keysOf(at(busStory("facts"), studio, style, 3)); slices.Contains(got, first[1]) {
		t.Fatal("another tempo is another recording")
	}
	calm := style
	calm.Roles = false
	if got := at(busStory("facts"), studio, calm, 0); got.Lines[0].Rate != 0 || got.Lines[2].PauseMs != plainPauseMs {
		t.Fatalf("%+v", got.Lines)
	}
	old := at(busStory(""), studio, style, 0) // a story from before the genres
	if len(old.Beats) != 0 || old.Lines[0].Rate != 0 {
		t.Fatalf("%+v", old)
	}

	e.Config.TTSProvider = "auto"
	if p := at(busStory("facts"), studio, style, 0); p.Mode != voiceWhole {
		t.Fatal("through the network a story is read as a whole")
	}
	talk := busStory("facts")
	talk.Scenes[1].Show = &staging.Show{Type: staging.Dialogue, Turns: []staging.Turn{{Who: "a", Text: "Міст?"}, {Who: "b", Text: "Ремонтують."}}}
	d := at(talk, studio, style, 0)
	if d.Mode != voiceLines || len(d.Lines) != 4 || d.Lines[2].Who != "b" || d.Lines[1].PauseMs != turnPauseMs || strVal(d.guest, "voice") != "uk-UA-OstapNeural" {
		t.Fatalf("%+v %v", d.Lines, d.guest)
	}
	if style.GuestVoiceID = "uk-UA-PolinaNeural"; strVal(at(talk, studio, style, 0).guest, "voice") != "uk-UA-OstapNeural" {
		t.Fatal("the host cannot talk to itself")
	}
}

func TestInspectVoice(t *testing.T) {
	e := &Engine{Root: t.TempDir()}
	p := e.planVoice(db.Brand{Language: "en-US"}, topicStoryboard{Scenes: []storyScene{{Narration: "The bus stops"}, {Narration: "Take a tram"}}},
		db.DefaultStudioBrand(), db.DefaultSpeechStyle(), true)
	words := []ttsWord{{0, 300, "The"}, {310, 600, "bus"}, {1700, 2000, "stops"}, {3100, 3300, "Take"}, {3310, 3400, "a"}, {3410, 3900, "tram"}}
	line := func(scene, from, to int) map[string]any {
		return map[string]any{"scene": scene, "who": "a", "start_ms": from, "end_ms": to}
	}
	data := map[string]any{"mode": "lines", "lines": []any{line(1, 0, 2000), line(2, 3100, 3900)}, "missing": []any{"bus"}}
	r, err := p.inspectVoice(data, words, 3950)
	if err != nil || len(r.Problems) != 3 || r.TailMs != 50 {
		t.Fatal(r, err) // a lost word, a hole inside a line and a cut ending, but not the pause between the scenes
	}
	if hint, ok := r.hint(); !ok || !strings.Contains(hint.Detail, "«bus»") {
		t.Fatal(hint)
	}
	data["lines"] = []any{line(2, 0, 2000), line(1, 3100, 3900)}
	if _, err := p.inspectVoice(data, words, 4200); err == nil {
		t.Fatal("lines in another order are another narration")
	}
	if r := (&voiceReport{Control: &speech.Result{Words: 2, Matched: 1, Doubts: []speech.Doubt{{Want: "09:00", Heard: "десята", Kind: speech.Number}}}}); true {
		if hint, ok := r.hint(); !ok || !strings.Contains(hint.Detail, "09:00") {
			t.Fatal(hint)
		}
	}
}

// A changed setting of the picture repeats neither the writer nor the voice, a changed word repeats one line.
// The old verdict goes away with the old file, and a video of the new route never approves itself.
func TestRemountRepeatsOnlyWhatChanged(t *testing.T) {
	ctx := context.Background()
	f := textFarm(t, newWriterMock())
	id := f.hosted(t, staging.Hosted)
	v, _ := f.board(t, id)
	style := db.DefaultStudioBrand()
	if err := f.Store.SetStudioBrand(ctx, v.BrandID, style, regressNow); err != nil {
		t.Fatal(err)
	}
	patch := func(p db.StudioPatch) {
		t.Helper()
		if err := f.Store.ApplyStudioPatch(ctx, v.BrandID, p, regressNow); err != nil {
			t.Fatal(err)
		}
	}
	patch(db.StudioPatch{Speech: json.RawMessage(`{"voice_mode":"lines"}`)})
	if _, err := f.Store.Writer().Exec("UPDATE brands SET auto_approve_policy='qc_pass'"); err != nil {
		t.Fatal(err)
	}
	if err := f.approve(t, id); err != nil {
		t.Fatal(err)
	}
	v, sb := f.board(t, id)
	if v.Status != "REVIEW_BUFFER" || !strings.Contains(v.QCReport, "new_route") {
		t.Fatal(v.Status, v.QCReport)
	}
	spoken := func() int {
		t.Helper()
		v, _ := f.board(t, id)
		var m renderManifest
		if json.Unmarshal([]byte(v.RenderManifest), &m) != nil || m.Speech == nil {
			t.Fatal(v.RenderManifest)
		}
		return m.Speech.Spoken
	}
	if n := spoken(); n != len(sb.Scenes) {
		t.Fatal(n)
	}
	calls, voices := len(f.prompts), f.voices(t, id)
	again := func() {
		t.Helper()
		v, _ := f.board(t, id)
		if _, err := Remount(ctx, PassOptions{Store: f.Store}, id, "stale"); err != ErrScriptChanged {
			t.Fatal(err)
		}
		if _, err := f.remount(ctx, "boot", v.Variant); err != nil {
			t.Fatal(err)
		}
	}
	colour := db.DefaultStudioU3()
	colour.SubColor = "#FFFFFF"
	if err := f.Store.SetStudioU3(ctx, v.BrandID, colour, regressNow); err != nil {
		t.Fatal(err)
	}
	again()
	if f.voices(t, id) != voices || len(f.prompts) != calls || spoken() != 0 {
		t.Fatal("another colour has repeated the voice or the writer")
	}

	word := strings.Trim(strings.Fields(sb.Scenes[2].Narration)[0], ",.!?")
	raw, _ := json.Marshal(map[string]any{"pronunciation": []speech.Entry{{Word: word, Say: "sample"}}})
	draft := VoiceDraft{Studio: style, VADTrim: true}
	draft.Speech, _ = db.DefaultSpeechStyle().With(json.RawMessage(`{"voice_mode":"lines"}`))
	draft.Speech, _ = draft.Speech.With(raw)
	view, err := OpenVoice(ctx, f.Store, f.Root, f.Config, id, draft)
	if err != nil || view.Fresh == 0 || view.Fresh >= len(sb.Scenes) || view.Lines[2].Kept || len(view.Lines[2].Said) == 0 {
		t.Fatalf("%v %+v", err, view)
	}
	patch(db.StudioPatch{Speech: raw})
	again()
	if spoken() != view.Fresh || len(f.prompts) != calls {
		t.Fatal(spoken(), view.Fresh)
	}
	if v, _ = f.board(t, id); v.QCStatus == "" || v.Status != "REVIEW_BUFFER" {
		t.Fatal(v.Status, v.QCStatus)
	}
	kept, _ := os.ReadDir(filepath.Join(f.voiceDir(id), "voice"))
	if len(kept) < len(sb.Scenes) {
		t.Fatal(len(kept))
	}
}
