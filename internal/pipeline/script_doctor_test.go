package pipeline

import (
	"strings"
	"testing"

	"farms/internal/db"
	"farms/internal/mascots"
)

func TestScriptDoctorReturnsFillerOnce(t *testing.T) {
	story := func(lines ...string) (s topicStoryboard) {
		for _, l := range lines {
			s.Scenes = append(s.Scenes, storyScene{Narration: l})
		}
		return s
	}
	root := "../.."
	filler := story("This is the ultimate, unmatched trailer.", "It takes the city to the NEXT LEVEL!")
	d := newScriptDoctor(root, "en-US")
	err := d.check(filler)
	if err == nil || !strings.Contains(err.Error(), "ultimate") || !strings.Contains(err.Error(), "next level") {
		t.Fatalf("filler passed: %v", err)
	}
	if d.check(filler) != nil {
		t.Fatal("the second version must pass: quality advice never blocks a video")
	}
	for name, s := range map[string]topicStoryboard{
		"one phrase":     story("The ultimate guide shows a pink car on Ocean Drive."),
		"part of a word": story("Ultimately the driver turns. Penultimate lap. Unmatchedness."),
	} {
		if err := newScriptDoctor(root, "en-US").check(s); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	for _, lang := range []string{"uk-UA", "de-DE", "es-ES", "pl-PL", "fr-FR"} {
		if len(newScriptDoctor(root, lang).phrases) < 5 {
			t.Errorf("%s has no phrases", lang)
		}
	}
	if newScriptDoctor(root, "ja-JP").check(filler) != nil {
		t.Error("a language without a list must pass")
	}
}

func TestFormatsAlternateUnlessTheBrandChoseOne(t *testing.T) {
	seen := map[string]bool{}
	for i := range formats {
		seen[formatInstruction("dynamic", i)] = true
	}
	if len(seen) != len(formats) || formatInstruction("dynamic", len(formats)) != formatInstruction("dynamic", 0) {
		t.Fatal("formats do not alternate")
	}
	if formatInstruction("top_list", 1) != "" {
		t.Fatal("a chosen shape must win")
	}
}

func TestHostExtras(t *testing.T) {
	sb := topicStoryboard{Scenes: []storyScene{{Narration: "One.", Mood: "calm", Keywords: []string{"One"}}, {Narration: "Two.", Mood: "epic"}}}
	spans := []span{{StartMs: 0, EndMs: 1000}, {StartMs: 1000, EndMs: 2500}}
	style, who := db.DefaultHostStyle(), mascots.Choice{ID: "neko", Path: "p", Hue: 40, Host: "a cat"}
	extras := map[string]any{"sub_style": map[string]any{"pos_pct": 30, "size": 70}}
	hostExtras(extras, style, who, true, sb, spans)
	m := extras["mascot"].(map[string]any)
	scenes := m["scenes"].([]map[string]any)
	if len(scenes) != 2 || scenes[1]["end_ms"] != spans[1].EndMs || scenes[1]["mood"] != "epic" || m["sub_pos_pct"] != 30 || m["hue"] != 40 {
		t.Fatalf("%+v", m)
	}
	if extras["sub_style"].(map[string]any)["key_color"] != "#FFB020" || len(extras["keywords"].([]string)) != 1 {
		t.Fatalf("%+v", extras)
	}
	extras = map[string]any{}
	hostExtras(extras, style, who, false, sb, spans)
	if _, on := extras["mascot"]; on {
		t.Fatal("no host was chosen")
	}
	if !strings.Contains(hostPersona("Vice", who, true), "a cat") || hostPersona("Vice", who, false) != "Vice" {
		t.Fatal("persona")
	}
}
