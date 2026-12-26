package server

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"farms/internal/db"
	"farms/internal/feeds"
	"farms/internal/pipeline"
)

// The studio compares the variant's own angle with the others by meaning, and only within one model.
func TestStudioNearestTopicIsSemantic(t *testing.T) {
	s, store, _ := newTestServer(t)
	ctx, now := context.Background(), time.Now()
	brand, err := store.CreateBrand(ctx, db.Brand{Name: "B", Slug: "b", Niche: "games", Language: "en-US", MarketCountry: "US", TargetTimezone: "UTC"}, now)
	if err != nil {
		t.Fatal(err)
	}
	var variants []string
	var angles []db.TopicAngle
	for _, title := range []string{"Secret economy", "Hidden money machine"} {
		topic, tErr := store.CreateTopic(ctx, brand.ID, "Topic "+title, nil, now)
		if tErr != nil {
			t.Fatal(tErr)
		}
		v, cErr := store.CreateStoryboard(ctx, topic, db.Storyboard{Script: "{}", Preset: "short_40s", AngleTitle: title, HookSummary: "why"}, now)
		if cErr != nil {
			t.Fatal(cErr)
		}
		list, _ := store.ListTopicAngles(ctx, topic.ID)
		variants, angles = append(variants, v.ID), append(angles, list...)
	}
	nearest := func() (out struct {
		N *nearestTopicView `json:"nearest_topic"`
	}) {
		rec := do(t, s.Handler(), "GET", "/api/studio/script/nearest?brand="+brand.ID+"&variant="+variants[1]+"&title=Hidden+money+machine&hook=spoken", nil, nil)
		if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &out) != nil {
			t.Fatalf("%d %s", rec.Code, rec.Body.String())
		}
		return out
	}
	put := func(a db.TopicAngle, version string) {
		if err := store.UpsertSemanticEmbedding(ctx, db.SemanticVector{EntityType: "angle", EntityID: a.ID, BrandID: brand.ID, ModelID: pipeline.SemanticModelID,
			ModelVersion: version, TextHash: pipeline.AngleTextHash(a.AngleTitle, a.HookSummary), Vector: []float32{1, 0}}, now); err != nil {
			t.Fatal(err)
		}
	}
	put(angles[0], "0")
	put(angles[1], pipeline.SemanticModelVersion)
	if got := nearest().N; got != nil && got.Method == "semantic" {
		t.Fatalf("vectors of different versions were compared: %+v", got)
	}
	put(angles[0], pipeline.SemanticModelVersion)
	if got := nearest().N; got == nil || got.Method != "semantic" || got.Title != "Secret economy" || got.SimilarityPct != 100 {
		t.Fatalf("nearest = %+v", got)
	}
}

// Manual promotion leaves a fact row even without the adapter, and never touches the network then.
func TestManualPromotionRecordsHeadlineFact(t *testing.T) {
	s, store, _ := newTestServer(t)
	ctx, now := context.Background(), time.Now()
	brand, err := store.CreateBrand(ctx, db.Brand{Name: "B", Slug: "b", Niche: "games", Language: "en-US", MarketCountry: "US", TargetTimezone: "UTC"}, now)
	if err != nil {
		t.Fatal(err)
	}
	feed, err := store.AddBrandFeed(ctx, brand.ID, "hackernews", "ai", "US", 60, now)
	if err != nil {
		t.Fatal(err)
	}
	items, err := store.UpsertFeedItems(ctx, feed, []db.FeedItem{{ExternalID: "1", Title: "Big release", URL: "https://news.example.com/a"}}, now)
	if err != nil || len(items) != 1 {
		t.Fatal(err)
	}
	if rec := do(t, s.Handler(), "POST", "/api/feeds/items/"+items[0].ID+"/promote", map[string]any{}, nil); rec.Code != 201 {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	fact, err := store.GetArticleFact(ctx, items[0].ID)
	if err != nil || !fact.HeadlineOnly || !strings.Contains(fact.Title, "Big release") || !feeds.IsHeadlineOnly(fact.ExtractedText) {
		t.Fatalf("%+v %v", fact, err)
	}
}
