package db

import (
	"context"
	"testing"
	"time"
)

func TestScriptTextLifecycle(t *testing.T) {
	ctx, now := context.Background(), time.Date(2026, 5, 20, 9, 0, 0, 0, time.UTC)
	store, _ := openMigratedTestStore(t)
	brand, err := store.CreateBrand(ctx, Brand{ID: "brand_text", Slug: "text", Name: "Text", Niche: "n", MarketCountry: "US", Language: "en-US", TargetTimezone: "UTC"}, now)
	if err != nil {
		t.Fatal(err)
	}
	topic, err := store.CreateTopic(ctx, brand.ID, "Lantern", nil, now)
	if err != nil || topic.Genre != "" {
		t.Fatal(topic, err)
	}
	for _, genre := range []string{"news", "auto", ""} {
		if err := store.SetTopicGenre(ctx, topic.ID, genre); err != nil {
			t.Fatal(err)
		}
		if got, err := store.GetTopic(ctx, topic.ID); err != nil || got.Genre != genre {
			t.Fatal(got.Genre, err)
		}
	}
	made := func(at time.Time) Variant {
		t.Helper()
		v, err := store.CreateStoryboard(ctx, topic, Storyboard{Script: `{"genre":"news","scenes":[{"id":"s1"}]}`, Preset: "short_40s", Hold: true, AngleTitle: "Bridge " + at.String(),
			Text: &ScriptText{OrderKey: "k", Review: "{}"}}, at)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	first, second := made(now), made(now.Add(time.Minute))
	if ready, err := store.ApprovedScripts(ctx, "k"); err != nil || len(ready) != 0 {
		t.Fatal(ready, err)
	}
	if waits, err := store.ScriptWaits(ctx, "k"); err != nil || !waits {
		t.Fatal(waits, err)
	}
	if err := store.ApproveScript(ctx, first, now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if store.ApproveScript(ctx, first, now.Add(2*time.Hour)) == nil {
		t.Fatal("the same revision was approved twice")
	}
	if ready, err := store.ApprovedScripts(ctx, "k"); err != nil || len(ready) != 1 || ready[0] != first.ID {
		t.Fatal(ready, err)
	}
	if text, err := store.ScriptText(ctx, second.ID); err != nil || text == nil || text.Approved {
		t.Fatal(text, err)
	}
	if other, err := store.ApprovedScripts(ctx, "other"); err != nil || len(other) != 0 {
		t.Fatal(other, err)
	}
}
