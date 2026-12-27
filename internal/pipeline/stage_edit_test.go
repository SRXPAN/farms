package pipeline

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"farms/internal/db"
	"farms/internal/models"
	"farms/internal/staging"
)

// helperStage answers for the drawn scenes like the real renderer. PIPE_HOST_LOST names the scene that has
// lost its character.
func helperStage(req models.AdapterRequest) (out []map[string]any) {
	mascot, _ := req.Payload["mascot"].(map[string]any)
	list, _ := mascot["scenes"].([]any)
	for _, raw := range list {
		m := raw.(map[string]any)
		if m["scene"] == nil {
			return nil
		}
		row := map[string]any{"scene": m["scene"], "host": m["show"] != staging.Shot, "side": "left", "pose": m["pose"], "reused": false, "problem": ""}
		if n, _ := json.Marshal(m["scene"]); string(n) == os.Getenv("PIPE_HOST_LOST") {
			row["host"], row["problem"] = false, "ведучий закриває обличчя"
		}
		out = append(out, row)
	}
	return out
}

func (f *moneyFarm) hosted(t *testing.T, style string) string {
	t.Helper()
	f.style(t, style)
	return f.held(t)
}

// rendered is the payload of the last render.
func (f *moneyFarm) rendered(t *testing.T, id string) map[string]any {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(f.voiceDir(id), "request.json"))
	var p map[string]any
	if err != nil || json.Unmarshal(raw, &p) != nil {
		t.Fatal(err)
	}
	return p
}

func (f *moneyFarm) voiceDir(id string) string {
	return filepath.Join(f.Root, "temp", db.TopicSourceID(f.topic.ID), id)
}

func (f *moneyFarm) voices(t *testing.T, id string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(f.voiceDir(id), "tts.calls"))
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// A video without one shot goes the whole way: no shot record is made up, the passport says what was drawn,
// and another pose repeats neither the writer nor the voice.
func TestVideoWithoutFootage(t *testing.T) {
	ctx := context.Background()
	f := textFarm(t, newWriterMock())
	id := f.hosted(t, staging.Hosted)
	if err := f.approve(t, id); err != nil {
		t.Fatal(err)
	}
	v, sb := f.board(t, id)
	if v.Status != "REVIEW_BUFFER" || f.scouts(t) != 0 || slices.ContainsFunc(sb.ShotIDs, func(s string) bool { return s != "" }) {
		t.Fatalf("%s %v, searches %d", v.Status, sb.ShotIDs, f.scouts(t))
	}
	for _, sc := range f.rendered(t, id)["scenes"].([]any) {
		if m := sc.(map[string]any); m["shot_path"] != nil && m["shot_path"] != "" || m["show"] == nil {
			t.Fatalf("a drawn scene asks for a file: %v", m)
		}
	}
	m := repairManifest(t, v)
	if len(m.Stage) != len(sb.Scenes) || !m.Stage[0].Host || !m.Stage[0].Must {
		t.Fatalf("%+v", m.Stage)
	}
	pass, err := f.Store.BuildVideoPassport(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(pass)
	if len(pass.Shots) != 0 || !strings.Contains(string(raw), `"stage":[{"scene":1`) || strings.Contains(string(raw), f.Root) {
		t.Fatalf("%s", raw)
	}

	calls, before := len(f.prompts), *sb.Scenes[2].Show
	next := before
	next.Pose, next.Emotion = "shrug", staging.Curious
	if err := SetShow(ctx, f.Store, f.Root, id, "stale", 3, next, regressNow); err != ErrScriptChanged {
		t.Fatal(err)
	}
	if err := SetShow(ctx, f.Store, f.Root, id, StoryRevision(v), 3, next, regressNow); err != nil {
		t.Fatal(err)
	}
	if err := SetShow(ctx, f.Store, f.Root, id, StoryRevision(v), 4, next, regressNow); err != ErrScriptChanged {
		t.Fatal("two editors saved over each other", err)
	}
	held, _ := f.board(t, id)
	if _, text := f.text(t, id); !held.StoryboardHold || held.QCStatus != "PENDING" || deref(held.VideoPath) != "" || !text.Approved {
		t.Fatalf("%+v", held)
	}
	if err := f.approve(t, id); err != nil {
		t.Fatal(err)
	}
	v, after := f.board(t, id)
	if got := repairManifest(t, v).Stage[2]; got.Pose != "shrug" || after.Scenes[2].Show.By != staging.ByAuthor || !slices.Equal(after.narration(), sb.narration()) {
		t.Fatalf("%+v", got)
	}
	if len(f.prompts) != calls || f.voices(t, id) != "." {
		t.Fatalf("a pose cost %d requests and voices %q", len(f.prompts)-calls, f.voices(t, id))
	}
}

// A scene that is lost without its host returns the video, an optional host only leaves a remark.
func TestLostHost(t *testing.T) {
	ctx := context.Background()
	t.Run("required", func(t *testing.T) {
		f := textFarm(t, newWriterMock())
		t.Setenv("PIPE_HOST_LOST", "2")
		id := f.hosted(t, staging.Hosted)
		_ = f.approve(t, id)
		v, _ := f.board(t, id)
		if v.Status == "REVIEW_BUFFER" || v.Status == "READY" || !strings.Contains(v.ErrorReason, "сцена 2") {
			t.Fatal(v.Status, v.ErrorReason)
		}
	})
	t.Run("optional", func(t *testing.T) {
		f := textFarm(t, newWriterMock())
		f.library(t, bridges(14)...)
		t.Setenv("PIPE_HOST_LOST", "2")
		id := f.hosted(t, staging.Mixed)
		if err := f.approve(t, id); err != nil {
			t.Fatal(err)
		}
		v, _ := f.board(t, id)
		hint, ok := repairManifest(t, v).hostHint()
		if v.Status != "REVIEW_BUFFER" || !ok || !strings.Contains(hint.Detail, "сцена 2") {
			t.Fatalf("%s %+v", v.Status, hint)
		}
	})
	t.Run("switched off before the voice", func(t *testing.T) {
		f := textFarm(t, newWriterMock())
		id := f.hosted(t, staging.Hosted)
		if _, err := f.Store.Writer().Exec("UPDATE studio_brand_settings SET mascot=''"); err != nil {
			t.Fatal(err)
		}
		err := f.approve(t, id)
		v, _ := f.board(t, id)
		if err == nil || !v.StoryboardHold || !strings.Contains(v.ErrorReason, "потребують ведучого") {
			t.Fatal(err, v.ErrorReason)
		}
		if _, err := os.Stat(filepath.Join(f.voiceDir(id), "tts.calls")); err == nil {
			t.Fatal("the voice was made for a video that cannot be shown")
		}
		if CheckStyle(ctx, f.Store, f.Root, f.topic.BrandID, StoryOrder{Genre: "news", Style: staging.Hosted}) == nil {
			t.Fatal("an order for a switched off host was accepted")
		}
	})
}

// The author gets a reason for everything that cannot be shown honestly.
func TestShowOfTheAuthor(t *testing.T) {
	ctx := context.Background()
	f := textFarm(t, newWriterMock())
	ids := f.library(t, bridges(14)...)
	id := f.hosted(t, staging.Mixed)
	set := func(scene int, show staging.Show) error {
		v, _ := f.board(t, id)
		return SetShow(ctx, f.Store, f.Root, id, StoryRevision(v), scene, show, regressNow)
	}
	number := func(value string) staging.Show {
		return staging.Show{Type: staging.Scheme, Emotion: staging.Neutral, Graphic: &staging.Graphic{Kind: staging.Number, Value: value, Unit: ""}}
	}
	for want, show := range map[string]staging.Show{
		"у доказах немає": number("47 000"), "лише звичайний текст": {Type: staging.Scheme, Emotion: staging.Neutral, Graphic: &staging.Graphic{Kind: staging.Title, Text: "$(calc) ../x"}},
		"невідомий вигляд": {Type: "script", Emotion: staging.Neutral}, "невідома емоція": {Type: staging.Host, Emotion: "rm -rf"},
		"репліки мають": {Type: staging.Dialogue, Emotion: staging.Neutral, Turns: []staging.Turn{{Who: "a", Text: "Other"}, {Who: "b", Text: "words"}}},
	} {
		if err := set(6, show); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", want, err)
		}
	}
	if err := set(99, number("7")); err == nil {
		t.Fatal("a scene that does not exist")
	}
	if err := set(6, number("09:00–12:00")); err != nil {
		t.Fatal(err)
	}
	if err := f.approve(t, id); err != nil {
		t.Fatal(err)
	}
	v, sb := f.board(t, id)
	if sb.ShotIDs[5] != "" || sb.ShotIDs[0] == "" || repairManifest(t, v).Stage[5].Graphic != staging.Number {
		t.Fatalf("%v", sb.ShotIDs)
	}
	// A shot chosen for a drawn scene brings the footage back, the other scenes stay.
	free := ""
	for _, shot := range ids {
		if !slices.Contains(sb.ShotIDs, shot) {
			free = shot
		}
	}
	if err := PickShot(ctx, f.Store, f.Root, id, StoryRevision(v), 6, free, false, regressNow); err != nil {
		t.Fatal(err)
	}
	if _, now := f.board(t, id); !now.Scenes[5].Show.NeedsShot() || now.ShotIDs[5] != free || !slices.Equal(now.ShotIDs[:5], sb.ShotIDs[:5]) {
		t.Fatalf("%+v %v", now.Scenes[5].Show, now.ShotIDs)
	}

	// A dialogue waits when the engine of the brand has no second voice, and goes on with another engine.
	studio := db.DefaultStudioBrand()
	studio.TTSEngine = "piper" // no model is installed in this farm
	if err := f.Store.SetStudioBrand(ctx, v.BrandID, studio, regressNow); err != nil {
		t.Fatal(err)
	}
	view, err := OpenStage(ctx, f.Store, f.Root, id)
	if err != nil {
		t.Fatal(err)
	}
	words := strings.Fields(view.Scenes[4].Text)
	talk := staging.Show{Type: staging.Dialogue, Emotion: staging.Neutral, Turns: []staging.Turn{{Who: "a", Text: strings.Join(words[:6], " ")}, {Who: "b", Text: strings.Join(words[6:], " ")}}}
	if err := set(5, talk); err != nil {
		t.Fatal(err)
	}
	if err := f.approve(t, id); err == nil || !strings.Contains(err.Error(), "другого голосу") {
		t.Fatal(err)
	}
	if v, _ = f.board(t, id); !v.StoryboardHold || !strings.Contains(v.ErrorReason, "другого голосу") {
		t.Fatalf("%+v", v.ErrorReason)
	}
	if err := f.Store.SetStudioBrand(ctx, v.BrandID, db.DefaultStudioBrand(), regressNow); err != nil {
		t.Fatal(err)
	}
	if err := f.approve(t, id); err != nil {
		t.Fatal(err)
	}
	v, _ = f.board(t, id)
	var m renderManifest
	if err := json.Unmarshal([]byte(v.RenderManifest), &m); err != nil || m.Speech == nil {
		t.Fatal(err, v.RenderManifest)
	}
	var who string
	for _, l := range m.Speech.Lines {
		if l.Scene == 5 {
			who += l.Who
		}
	}
	if who != "ab" || m.Speech.Mode != voiceLines {
		t.Fatalf("%s %+v", who, m.Speech)
	}
}

// The request for one frame carries the draft of the author and saves nothing.
func TestStageFrameSavesNothing(t *testing.T) {
	ctx := context.Background()
	f := textFarm(t, newWriterMock())
	id := f.hosted(t, staging.Hosted)
	before, _ := f.board(t, id)
	p, err := StageFrame(ctx, f.Store, f.Root, id, 2, staging.Show{Type: staging.Reaction, Emotion: staging.Shock, Side: "right"})
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(p)
	if p["mode"] != "scene_frame" || !strings.Contains(string(raw), `"show":"reaction"`) || !strings.Contains(string(raw), `"side":"right"`) {
		t.Fatalf("%s", raw)
	}
	if _, err := StageFrame(ctx, f.Store, f.Root, id, 2, staging.Show{Type: staging.Corner, Emotion: staging.Shock}); err == nil || !strings.Contains(err.Error(), "ще не обрано") {
		t.Fatal(err)
	}
	if after, _ := f.board(t, id); after.UpdatedAt != before.UpdatedAt || after.ScriptJSON != before.ScriptJSON {
		t.Fatal("a preview has changed the video")
	}
}

// An offer of the writer is optional: a malformed one is dropped, a wrong one is not drawn.
func TestWriterOffersAShow(t *testing.T) {
	for name, offer := range map[string]any{
		"malformed": part{"type": "scheme", "emotion": "neutral", "graphic": part{"kind": "number", "value": 47000}},
		"unproven":  part{"type": "scheme", "emotion": "neutral", "graphic": part{"kind": "number", "value": "47 000", "unit": "visitors"}},
		"proven":    part{"type": "scheme", "emotion": "neutral", "graphic": part{"kind": "number", "value": "09:00", "text": "The tour opens"}},
		"author":    part{"type": "dialogue", "emotion": "humor", "by": "author", "must": true},
	} {
		t.Run(name, func(t *testing.T) {
			m := newWriterMock()
			m.script = func(int) string {
				s := bridgeScenes()
				s[3]["show"] = offer
				return scriptReply(s)
			}
			f := textFarm(t, m)
			_, sb := f.board(t, f.hosted(t, staging.Hosted))
			show := sb.Scenes[3].Show
			if m.calls["script"] != 1 || show.By != "" || show.Type == staging.Dialogue || show.Emotion == staging.Humor {
				t.Fatalf("%d calls, %+v", m.calls["script"], show)
			}
			if got := show.Graphic != nil && show.Graphic.Value == "09:00"; got != (name == "proven") {
				t.Fatalf("%+v", show.Graphic)
			}
			if show.Graphic != nil && strings.Contains(show.Graphic.Value, "47") {
				t.Fatalf("%+v", show.Graphic)
			}
		})
	}
}
