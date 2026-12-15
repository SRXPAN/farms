package feeds

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"farms/internal/db"
	"farms/migrations"
)

func TestPollerAllFiveOpenSourceProvidersDedupAndPromote(t *testing.T) {
	ctx := context.Background()
	store, err := db.Open(filepath.Join(t.TempDir(), "factory.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if err := store.MigrateFS(ctx, migrations.FS); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	b, err := store.CreateBrand(ctx, db.Brand{Name: "TechGame", Slug: "tg", Niche: "tech", Language: "en-US", MarketCountry: "US", TargetTimezone: "UTC"}, now)
	if err != nil {
		t.Fatal(err)
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/gp"):
			fmt.Fprint(w, `[{"id":42,"title":"Free Cyberpunk DLC","description":"Claim free DLC","open_giveaway_url":"https://gp.example/42","published_date":"2026-12-15"}]`)
		case strings.HasPrefix(r.URL.Path, "/steam/ISteamNews/GetNewsForApp/v2/"):
			fmt.Fprint(w, `{"appnews":{"newsitems":[{"gid":"g1","title":"Counter-Strike 2 Major Update","url":"https://steam.example/g1","contents":"New map","date":1765800000}]}}`)
		case r.URL.Path == "/hn/topstories.json":
			fmt.Fprint(w, `[101,102]`)
		case r.URL.Path == "/hn/item/101.json":
			fmt.Fprint(w, `{"id":101,"title":"Open-Source AI Model Runs Locally","url":"https://hn.example/101","time":1765800000,"score":512}`)
		case r.URL.Path == "/hn/item/102.json":
			fmt.Fprint(w, `{"id":102,"title":"Cooking Pasta Tips","url":"https://hn.example/102","time":1765800000,"score":99}`)
		case r.URL.Path == "/reddit/r/artificial/hot.json":
			// Duplicate title with HN 101 to verify cross-feed title fingerprint dedup!
			fmt.Fprint(w, `{"data":{"children":[{"data":{"id":"r1","title":"Open-Source AI Model Runs Locally!","permalink":"/r/artificial/comments/r1","selftext":"details","created_utc":1765800100,"stickied":false}},{"data":{"id":"r2","title":"Local LLM Benchmark 2026","permalink":"/r/artificial/comments/r2","selftext":"fast","created_utc":1765800200,"stickied":false}}]}}`)
		case strings.HasPrefix(r.URL.Path, "/trends"):
			fmt.Fprint(w, `<rss><channel><item><title>GTA 6 Trailer 3</title><link>https://trends.example/gta6</link><pubDate>Tue, 15 Dec 2026 10:00:00 +0000</pubDate><description>Trending</description></item></channel></rss>`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	for _, f := range []struct{ prov, target, geo string }{
		{"gamerpower", "pc", "US"},
		{"steam_news", "730", "US"},
		{"hackernews", "ai", "US"},
		{"reddit_json", "artificial", "US"},
		{"google_trends_rss", "", "US"},
	} {
		if _, err := store.AddBrandFeed(ctx, b.ID, f.prov, f.target, f.geo, 60, now); err != nil {
			t.Fatalf("AddBrandFeed(%s): %v", f.prov, err)
		}
	}

	poller := &Poller{
		Client:           srv.Client(),
		Now:              func() time.Time { return now },
		GamerPowerBase:   srv.URL + "/gp",
		SteamBase:        srv.URL + "/steam",
		HackerNewsBase:   srv.URL + "/hn",
		RedditBase:       srv.URL + "/reddit",
		GoogleTrendsBase: srv.URL + "/trends",
	}

	rep, err := poller.PollAll(ctx, store, true, false)
	if err != nil || rep.Polled != 5 || len(rep.Errors) != 0 {
		t.Fatalf("first poll unexpected: %+v err=%v", rep, err)
	}
	// Expected unique items: GP(1) + Steam(1) + HN AI-filtered(1) + Reddit(1 non-dup, r1 deduped by title_fp) + Trends(1) = 5.
	if rep.Added != 5 {
		t.Fatalf("expected 5 deduplicated items across 5 providers, got %d", rep.Added)
	}

	// Second poll must add 0 duplicates.
	rep2, err := poller.PollAll(ctx, store, true, false)
	if err != nil || rep2.Added != 0 {
		t.Fatalf("second poll must add 0 duplicates: %+v err=%v", rep2, err)
	}

	items, err := store.ListFeedItems(ctx, b.ID, 20)
	if err != nil || len(items) != 5 {
		t.Fatalf("ListFeedItems: len=%d err=%v", len(items), err)
	}
	// Promote first item -> creates draft Topic (autopilot_enabled=0).
	top, err := store.PromoteFeedItemToTopic(ctx, items[0].ID, now)
	if err != nil || top.BrandID != b.ID || top.AutopilotEnabled {
		t.Fatalf("PromoteFeedItemToTopic unexpected: %+v err=%v", top, err)
	}
	if err := store.DismissFeedItem(ctx, items[1].ID); err != nil {
		t.Fatal(err)
	}
	after, _ := store.ListFeedItems(ctx, b.ID, 20)
	if len(after) != 4 {
		t.Fatalf("expected 4 items after dismiss, got %d", len(after))
	}
}
