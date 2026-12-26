package pipeline

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"farms/internal/db"
)

func TestStudioStorySettingsInPromptAndSavedStoryboard(t *testing.T) {
	f := newMoneyFarm(t, func(prompt string, call int) string {
		// A model may disregard the director's opening choice.
		raw := storyReply("Walking through the city", plainCaption, 6)
		var story topicStoryboard
		if err := json.Unmarshal([]byte(raw), &story); err != nil {
			t.Error(err)
			return raw
		}
		story.Scenes[0].Shot, story.Scenes[4].Shot = story.Scenes[4].Shot, story.Scenes[0].Shot
		b, _ := json.Marshal(story)
		return string(b)
	})
	ctx := context.Background()
	pool, err := f.Store.ListCleanTopicShots(ctx, f.topic.ID)
	if err != nil || len(pool) <= storyMaxShots {
		t.Fatal(err)
	}
	target := pool[len(pool)-1].ID
	if err = f.Store.PinTopicShot(ctx, target, true); err != nil {
		t.Fatal(err)
	}
	st := db.DefaultStudioBrand()
	st.TonePreset = "storytelling"
	st.CustomInstruction = "Focus on the tram stop"
	st.AngleStrictness = "balanced"
	if err = f.Store.SetStudioBrand(ctx, f.topic.BrandID, st, regressNow); err != nil {
		t.Fatal(err)
	}
	got, err := f.orderStories(ctx, f.topic.ID, 1, StoryOrder{Hold: true})
	if err != nil || len(got.Created) != 1 || len(f.prompts) != 1 {
		t.Fatal(got, err)
	}
	for _, hint := range []string{"Tell a short story", st.CustomInstruction, "new thesis", "chose shot 1"} {
		if !strings.Contains(f.prompts[0], hint) {
			t.Fatal("missing instruction", hint)
		}
	}
	v, err := f.Store.GetVariantView(ctx, got.Created[0])
	var story topicStoryboard
	if err != nil || json.Unmarshal([]byte(v.ScriptJSON), &story) != nil || len(story.ShotIDs) != 6 {
		t.Fatal(v, err)
	}
	if story.ShotIDs[0] != target || story.Scenes[0].Shot != 1 || story.Scenes[4].Shot != 5 || story.ShotIDs[4] != pool[4].ID {
		t.Fatalf("opening shot was not swapped safely: %+v", story)
	}
	if err = f.Store.MarkTopicShot(ctx, target, false); err != nil {
		t.Fatal(err)
	}
	if err = f.Store.PinTopicShot(ctx, target, true); err == nil {
		t.Fatal("pinned a rejected shot")
	}
	if pins, err := f.Store.ShotPinMap(ctx, f.topic.ID); err != nil || pins[target] {
		t.Fatal(pins, err)
	}
}

func TestStudioAngleModes(t *testing.T) {
	old := db.TopicAngle{AngleTitle: "Tram map for London", HookSummary: "The first train before sunrise"}
	for _, mode := range []string{"strict", "balanced", "free"} {
		if !duplicateInMode(mode, old, "  TRAM map for  London ", "A different thesis") {
			t.Fatal("repeated title", mode)
		}
		if got := duplicateInMode(mode, old, "London tram map", "An unrelated tour after dark"); got != (mode == "strict") {
			t.Fatal("paraphrase", mode, got)
		}
		if got := duplicateInMode(mode, old, "A different map", old.HookSummary); got != (mode != "free") {
			t.Fatal("hook", mode, got)
		}
	}
	for _, style := range db.TonePresets {
		if styleInstructions(db.StudioBrand{TonePreset: style}, false) == "" {
			t.Fatal(style)
		}
	}
}
