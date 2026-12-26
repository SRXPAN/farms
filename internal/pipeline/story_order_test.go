package pipeline

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"farms/internal/db"
	"farms/internal/monetize"
)

// The idea typed for one launch leads its scripts and leaves the topic untouched.
func TestStoryOrder(t *testing.T) {
	ctx := context.Background()
	f := newMoneyFarm(t, func(prompt string, call int) string {
		scenes := 13
		if strings.Contains(prompt, "95-125 words") {
			scenes = 7
		}
		return storyReply(fmt.Sprintf("Angle %d", call), plainCaption, scenes)
	})
	if err := f.Store.SetTopicPolicy(ctx, f.topic.ID, monetize.Policy{Preset: monetize.Rewards70, CTA: monetize.CTAOff}); err != nil {
		t.Fatal(err)
	}
	brief := "Focus on the night city"
	if _, err := f.Store.UpdateTopicDetails(ctx, f.topic.ID, db.TopicPatch{AngleBrief: &brief}, regressNow); err != nil {
		t.Fatal(err)
	}
	order := StoryOrder{Angle: "three secret {{police}} mechanics", Preset: monetize.Short40, Count: 2, Hold: true}
	gen, sum, err := f.makeOrder(ctx, "boot", f.topic.ID, order)
	if err != nil || len(gen.Created) != 2 || sum.VariantsRendered != 0 || len(f.prompts) != 2 {
		t.Fatalf("%+v %+v prompts=%d %v", gen, sum, len(f.prompts), err)
	}
	for i, id := range gen.Created {
		if p := f.prompts[i]; !strings.Contains(p, "MAIN DIRECTION") || !strings.Contains(p, "three secret (police) mechanics") ||
			!strings.Contains(p, brief) || strings.Index(p, "MAIN DIRECTION") > strings.Index(p, brief) {
			t.Fatal(p)
		}
		if v, err := f.Store.GetVariantView(ctx, id); err != nil || !v.StoryboardHold || v.DurationPreset != monetize.Short40 {
			t.Fatal(v, err)
		}
	}
	topic, err := f.Store.GetTopic(ctx, f.topic.ID)
	if err != nil || topic.AngleBrief != brief {
		t.Fatal(topic, err)
	}
	// Without an idea the variable is exactly what it was before.
	for _, focus := range []string{"", brief} {
		if got := (StoryOrder{Angle: "  "}).briefVar(focus); got != topicAngleBriefVar(focus) {
			t.Fatal(got)
		}
	}
	if _, err := CleanAngle(strings.Repeat("я", 601)); err == nil {
		t.Fatal("a too long idea was accepted")
	}
}
