package server

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"farms/internal/db"
)

func TestFeedsHTTPAPI(t *testing.T) {
	s, call, _, _ := workbench(t)
	ctx := context.Background()
	brands, err := s.opts.Store.ListBrands(ctx)
	if err != nil || len(brands) == 0 {
		t.Fatalf("expected seeded brand: %+v err=%v", brands, err)
	}
	brandID := brands[0].ID

	// CSRF guard rejects missing X-Factory-UI header.
	if rec := do(t, s.Handler(), http.MethodPost, "/api/feeds", map[string]any{"brand_id": brandID, "provider": "gamerpower"}, func(r *http.Request) {
		r.Header.Del("X-Factory-UI")
	}); rec.Code != 403 {
		t.Fatalf("expected 403 without CSRF header, got %d", rec.Code)
	}

	raw := call("POST", "/api/feeds", map[string]any{"brand_id": brandID, "provider": "steam_news", "target": "730", "geo": "US"}, 201)
	var created db.BrandFeed
	if err := json.Unmarshal([]byte(raw), &created); err != nil || created.ID == "" {
		t.Fatalf("create feed: %s err=%v", raw, err)
	}
	call("PUT", "/api/feeds/"+created.ID, map[string]string{"status": "PAUSED"}, 200)

	// Seed an item and promote it via HTTP.
	items, err := s.opts.Store.UpsertFeedItems(ctx, created, []db.FeedItem{{ExternalID: "e1", Title: "CS2 New Operation"}}, time.Now())
	if err != nil || len(items) != 1 {
		t.Fatalf("seed item: %+v err=%v", items, err)
	}
	call("POST", "/api/feeds/items/"+items[0].ID+"/promote", nil, 201)
	call("GET", "/api/feeds", nil, 200)
	call("DELETE", "/api/feeds/"+created.ID, nil, 200)
}
