package db

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

func openTopicStore(t *testing.T) (*Store, Brand) {
	t.Helper()
	store, err := Open(filepath.Join(t.TempDir(), "factory.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	ctx := context.Background()
	if err := store.MigrateDir(ctx, filepath.Join("..", "..", "migrations")); err != nil {
		t.Fatalf("migrations incl. 0002_topics.sql: %v", err)
	}
	b, err := store.CreateBrand(ctx, Brand{Slug: "b", Name: "B", Niche: "games", Language: "en-US", MarketCountry: "US", TargetTimezone: "UTC"}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	return store, b
}

func TestTopicShotsVerdictsAndManualOverride(t *testing.T) {
	store, b := openTopicStore(t)
	ctx, now := context.Background(), time.Now()
	topic, err := store.CreateTopic(ctx, b.ID, "  GTA 6 ", []string{"official trailer", " "}, now)
	if err != nil || topic.Query != "GTA 6" || topic.Language != "en-US" || len(topic.SearchModifiers) != 1 {
		t.Fatalf("CreateTopic: %+v %v", topic, err)
	}
	if _, err := store.CreateTopic(ctx, b.ID, "GTA 6", nil, now); err == nil {
		t.Error("duplicate topic for the same brand must be rejected")
	}
	shots := []TopicShot{{FilePath: "a.mp4", ThumbPath: "a.jpg", DurationMs: 3000}, {FilePath: "b.mp4", ThumbPath: "b.jpg", DurationMs: 4000}}
	ins, err := store.InsertTopicShots(ctx, topic.ID, shots, now)
	if err != nil || len(ins) != 2 {
		t.Fatal(err)
	}
	if again, _ := store.InsertTopicShots(ctx, topic.ID, shots[:1], now); again[0].ID != ins[0].ID {
		t.Error("shot IDs must be deterministic and inserts idempotent")
	}
	if err := store.MarkTopicShot(ctx, ins[0].ID, false); err != nil { // human says: bad
		t.Fatal(err)
	}
	if err := store.ApplyShotVerdicts(ctx, []ShotVerdict{{ShotID: ins[0].ID, IsClean: true, Tags: []string{"car"}},
		{ShotID: ins[1].ID, IsClean: true, Tags: []string{"city"}}}); err != nil {
		t.Fatal(err)
	}
	clean, _ := store.ListCleanTopicShots(ctx, topic.ID)
	if len(clean) != 1 || clean[0].ID != ins[1].ID {
		t.Fatalf("Vision must never override a manual verdict: %+v", clean)
	}
	got, _ := store.GetTopicShot(ctx, ins[0].ID)
	if !got.Manual || got.IsClean == nil || *got.IsClean || got.VisualTags[0] != "car" {
		t.Errorf("manual shot keeps verdict but gets tags: %+v", got)
	}
	tp, _ := store.GetTopic(ctx, topic.ID)
	if tp.ShotsClean != 1 || tp.ShotsRejected != 1 || tp.ShotsUntagged != 0 {
		t.Errorf("counters: %+v", tp)
	}
	if del, err := store.DeleteTopicShot(ctx, ins[0].ID); err != nil || del.FilePath != "a.mp4" {
		t.Errorf("delete: %+v %v", del, err)
	}
}

func TestCreateTopicVideoBuildsTheVariantChain(t *testing.T) {
	store, b := openTopicStore(t)
	ctx, now := context.Background(), time.Now()
	topic, _ := store.CreateTopic(ctx, b.ID, "GTA 6", nil, now)
	v1, err := store.CreateTopicVideo(ctx, topic, "", `{"hook_text":"h"}`, now)
	if err != nil {
		t.Fatal(err)
	}
	v2, err := store.CreateTopicVideo(ctx, topic, "en-US-AndrewNeural", `{"hook_text":"h2"}`, now.Add(time.Second))
	if err != nil || v1.ID == v2.ID || v1.ClipID == v2.ClipID {
		t.Fatalf("each topic video needs its own clip/variant: %v %+v %+v", err, v1, v2)
	}
	vars, _ := store.ListVariantsBySource(ctx, TopicSourceID(topic.ID))
	if len(vars) != 2 || vars[0].Status != "MUTATED" || vars[0].RecipeID != TopicRecipeID {
		t.Fatalf("variants must be MUTATED topic_autopilot rows: %+v", vars)
	}
	src, _ := store.GetSource(ctx, TopicSourceID(topic.ID))
	if src.OriginPlatform != TopicOrigin || src.Status != "CLIPPED" {
		t.Errorf("synthetic topic source: %+v", src)
	}
	if err := store.AddTopicAngle(ctx, TopicAngle{TopicID: topic.ID, AngleTitle: "Map", VariantID: v1.ID}, now); err != nil {
		t.Fatal(err)
	}
	if a, _ := store.ListTopicAngles(ctx, topic.ID); len(a) != 1 || a[0].VariantID != v1.ID {
		t.Errorf("angles: %+v", a)
	}
}

func TestUpdateTopicDetailsAndBrief(t *testing.T) {
	store, b := openTopicStore(t)
	ctx, now := context.Background(), time.Now()
	t1, err := store.CreateTopic(ctx, b.ID, "GTA 6", []string{"official trailer"}, now)
	if err != nil {
		t.Fatal(err)
	}
	if t1.AngleBrief != "" {
		t.Fatalf("expected empty default angle_brief, got %q", t1.AngleBrief)
	}
	if _, err := store.CreateTopic(ctx, b.ID, "Other Topic", nil, now); err != nil {
		t.Fatal(err)
	}
	newQuery := "GTA VI Details"
	newMods := []string{"GTA 6 gameplay trailer 4K", " ", "https://youtube.com/watch?v=abc123"}
	newBrief := "Факти про фізику, деталі світу й секрети, без клікбейту"
	updated, err := store.UpdateTopicDetails(ctx, t1.ID, TopicPatch{
		Query:           &newQuery,
		SearchModifiers: &newMods,
		AngleBrief:      &newBrief,
	}, now.Add(time.Minute))
	if err != nil {
		t.Fatalf("UpdateTopicDetails: %v", err)
	}
	if updated.Query != newQuery || updated.AngleBrief != newBrief || len(updated.SearchModifiers) != 2 {
		t.Fatalf("unexpected updated topic: %+v", updated)
	}
	dup := "Other Topic"
	if _, err := store.UpdateTopicDetails(ctx, t1.ID, TopicPatch{Query: &dup}, now); err == nil {
		t.Fatal("expected duplicate topic query error")
	}
	emptyBrief := ""
	cleared, err := store.UpdateTopicDetails(ctx, t1.ID, TopicPatch{AngleBrief: &emptyBrief}, now)
	if err != nil || cleared.AngleBrief != "" || cleared.Query != newQuery {
		t.Fatalf("partial brief clear failed: %+v %v", cleared, err)
	}
}
