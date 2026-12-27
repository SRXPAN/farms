package server

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"farms/internal/db"
	"farms/internal/monetize"
	"farms/internal/pipeline"
)

// The voice studio over the real routes: a draft shows its cost and changes nothing, a foreign voice and a stale
// revision are refused.
func TestVoiceStudioOverHTTP(t *testing.T) {
	s, request, topic, _ := workbench(t)
	ctx, store, now := context.Background(), s.opts.Store, time.Now()
	v, err := store.CreateStoryboard(ctx, topic, db.Storyboard{Script: strings.ReplaceAll(bareScript, "%TOPIC%", topic.ID), Preset: monetize.Short40, Hold: true, AngleTitle: "Quiet escape",
		Text: &db.ScriptText{OrderKey: "k", Review: `{"critic":"m"}`}}, now.Add(-time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	plan := func(settings string, status int) pipeline.VoiceView {
		t.Helper()
		var view pipeline.VoiceView
		body := request("POST", "/api/studio/voice/plan", map[string]any{"variant_id": v.ID, "settings": json.RawMessage(settings)}, status)
		if status == 200 && json.Unmarshal([]byte(body), &view) != nil {
			t.Fatal(body)
		}
		return view
	}
	view := plan(`{"voice_mode":"lines"}`, 200)
	if view.Mode != "lines" || len(view.Lines) != 3 || view.Fresh != 3 || view.Revision != "" || view.Lines[0].Kept || view.Audio {
		t.Fatalf("%+v", view)
	}
	word := strings.Trim(strings.Fields(view.Lines[0].Text)[0], ",.!?")
	raw, _ := json.Marshal(map[string]any{"voice_mode": "whole", "pronunciation": []map[string]string{{"word": word, "say": "sample"}}})
	if view = plan(string(raw), 200); view.Mode != "whole" || len(view.Lines[0].Said) != 1 || view.Lines[0].Said[0].Say != "sample" {
		t.Fatalf("%+v", view)
	}
	if saved, err := store.GetSpeechStyle(ctx, topic.BrandID); err != nil || saved.Mode != "auto" || len(saved.Pronunciation) != 0 {
		t.Fatalf("a draft was saved: %+v %v", saved, err)
	}
	for _, bad := range []string{`{"voice_mode":"sung"}`, `{"guest_voice_id":"uk_UA-lada-x_low"}`, `{"tts_engine":"nope"}`, `[]`} {
		plan(bad, 400)
	}

	node := func(settings map[string]any, status int) string {
		return request("PUT", "/api/studio/node/settings", map[string]any{"type": "voice", "brand_id": topic.BrandID, "settings": settings}, status)
	}
	node(map[string]any{"pronunciation": []map[string]string{{"word": "GTA", "say": "gee tee ay"}}, "voice_mode": "lines", "voice_check": true}, 200)
	node(map[string]any{"guest_voice_id": "uk_UA-lada-x_low"}, 400)
	node(map[string]any{"pronunciation": []map[string]string{{"word": "GTA", "say": ""}}}, 400)
	if saved, err := store.GetSpeechStyle(ctx, topic.BrandID); err != nil || saved.Mode != "lines" || !saved.Check || len(saved.Pronunciation) != 1 {
		t.Fatalf("%+v %v", saved, err)
	}

	said := request("POST", "/api/studio/voice/say", map[string]any{"brand_id": topic.BrandID, "text": "GTA opens at 9:30", "pronunciation": []map[string]string{{"word": "GTA", "say": "gee tee ay"}}}, 200)
	if !strings.Contains(said, "gee tee ay") || !strings.Contains(said, "nine thirty") || !strings.Contains(said, `"screen":"9:30"`) {
		t.Fatal(said)
	}
	request("POST", "/api/studio/voice/say", map[string]any{"brand_id": topic.BrandID, "text": strings.Repeat("a", 601)}, 400)
	request("POST", "/api/studio/voice/say", map[string]any{"brand_id": "none", "text": "a"}, 404)

	request("POST", "/api/studio/remount", map[string]any{"variant_id": v.ID, "revision": ""}, 409)
	request("POST", "/api/studio/remount", map[string]any{"variant_id": v.ID, "revision": "stale"}, 409)
	request("POST", "/api/studio/remount", map[string]any{"variant_id": "../x", "revision": "a"}, 400)

	request("POST", "/api/studio/captions", map[string]any{"variant_id": v.ID, "sub_font": "Montserrat-Bold", "sub_size": 64}, 400) // no voice yet
	request("POST", "/api/studio/captions", map[string]any{"variant_id": v.ID, "sub_size": 500}, 400)

	if made := request("POST", "/api/builtin-sound", map[string]any{}, 201); !strings.Contains(made, `"kind":"sfx"`) {
		t.Fatal(made)
	}
	if _, err := os.Stat(filepath.Join(s.opts.Root, "data", "assets", "rights.json")); err == nil {
		t.Fatal("a generated sound must wait for the confirmation of the owner")
	}
}
