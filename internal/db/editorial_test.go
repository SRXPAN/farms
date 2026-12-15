package db

import (
	"context"
	"testing"
	"time"

	"farms/internal/monetize"
)

func TestFootageIsolationAtomicStoryboardAndUsage(t *testing.T) {
	ctx, now := context.Background(), time.Now()
	s, b := openTopicStore(t)
	a, _ := s.CreateTopic(ctx, b.ID, "Original", nil, now)
	other, err := s.CreateBrand(ctx, Brand{Slug: "other", Name: "Other", Language: "en-US", MarketCountry: "US", TargetTimezone: "UTC", Niche: "games"}, now)
	if err != nil {
		t.Fatal(err)
	}
	dest, _ := s.CreateTopic(ctx, other.ID, "Remix", nil, now)
	add := func(topic, raw string) string {
		shots, err := s.InsertTopicShots(ctx, topic, []TopicShot{{FilePath: "test.mp4", DurationMs: 3000, SourceURL: raw}}, now)
		if err != nil {
			t.Fatal(err)
		}
		if err := s.MarkTopicShot(ctx, shots[0].ID, true); err != nil {
			t.Fatal(err)
		}
		return shots[0].ID
	}
	own := add(a.ID, "https://youtu.be/abcd1234")
	id := add(dest.ID, "https://www.youtube.com/shorts/abcd1234?foo=bar")
	if shots, err := s.ListCleanTopicShots(ctx, dest.ID); err != nil || len(shots) != 0 {
		t.Fatal(shots, err)
	}
	if err = s.SetAutoTopic(ctx, dest.ID, true, 1, 6, true); err != nil {
		t.Fatal(err)
	}
	if shots, err := s.ListCleanTopicShots(ctx, dest.ID); err != nil || len(shots) != 1 || shots[0].ID != id {
		t.Fatal(shots, err)
	}
	makeStory := func(angle string) (Variant, error) {
		return s.CreateStoryboard(ctx, a, Storyboard{AngleTitle: angle, Script: "{}", Preset: monetize.Short40, ShotIDs: []string{own}}, now)
	}
	first, err := makeStory("First")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = makeStory("First"); err == nil {
		t.Fatal("duplicate angle should abort whole transaction")
	}
	if v, _ := s.ListVariantsBySource(ctx, TopicSourceID(a.ID)); len(v) != 1 {
		t.Fatal("orphaned variants", v)
	}
	if _, err = makeStory("Second"); err != nil {
		t.Fatal(err)
	}
	if _, err = makeStory("Third"); err != nil {
		t.Fatal(err)
	}
	if _, err = makeStory("Fourth"); err == nil {
		t.Fatal("reuse limit bypassed")
	}
	if a, err := s.ListTopicAngles(ctx, a.ID); err != nil || len(a) != 3 {
		t.Fatal(a, err)
	}
	if clean, fresh, err := s.ShotStock(ctx, a.ID); err != nil || clean != 0 || fresh != 0 {
		t.Fatal(clean, fresh, err)
	}
	if shots, err := s.EditorialShots(ctx, a.ID, first.ID); err != nil || len(shots) != 1 {
		t.Fatal("cannot reopen", err)
	}
	execSeed(t, s, "UPDATE variants SET status='RENDERING' WHERE id=?", first.ID)
	save := func(ids ...string) error { return s.SaveRenderManifest(ctx, first.ID, "v", "c", 25, "{}", now, ids...) }
	if err := save(own, id); err == nil {
		t.Fatal("foreign shot")
	}
	execSeed(t, s, "CREATE TRIGGER fail_touch BEFORE UPDATE OF usage_count ON topic_shots BEGIN SELECT RAISE(ABORT,'simulated write failure'); END")
	if err := save(own); err == nil {
		t.Fatal("shot failure ignored")
	}
	if v, err := s.GetVariantView(ctx, first.ID); err != nil || v.Status != "RENDERING" || v.VideoPath != nil {
		t.Fatal("partial save", err, v)
	}
	execSeed(t, s, "DROP TRIGGER fail_touch")
	for range 2 {
		execSeed(t, s, "UPDATE variants SET status='RENDERING' WHERE id=?", first.ID)
		if err := save(own); err != nil {
			t.Fatal(err)
		}
	}
	if sh, err := s.GetTopicShot(ctx, own); err != nil || sh.UsageCount != 1 {
		t.Fatal(sh, err)
	}
}
