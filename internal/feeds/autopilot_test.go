package feeds

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	_ "time/tzdata"

	"farms/internal/db"
	"farms/migrations"
)

func TestAutomaticHeadlinesShareLocalDayAndRunOnce(t *testing.T) {
	ctx := context.Background()
	s, err := db.Open(filepath.Join(t.TempDir(), "factory.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.MigrateFS(ctx, migrations.FS); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 22, 4, 0, 0, 0, time.UTC) // 23:00 in New York
	b, err := s.CreateBrand(ctx, db.Brand{Name: "Feed", Slug: "feed", Niche: "games", Language: "en-US", MarketCountry: "US", TargetTimezone: "America/New_York"}, now)
	if err != nil {
		t.Fatal(err)
	}
	var feed db.BrandFeed
	for _, target := range []string{"pc", "mobile"} {
		feed, err = s.AddBrandFeed(ctx, b.ID, "gamerpower", target, "US", 15, now)
		if err != nil {
			t.Fatal(err)
		}
		if err := s.SetFeedAutopilot(ctx, feed.ID, true, now); err != nil {
			t.Fatal(err)
		}
		if err := s.SetBrandFeedAutoDraft(ctx, feed.ID, false, now); err != nil {
			t.Fatal(err)
		}
	}
	feed, err = s.AddBrandFeed(ctx, b.ID, "gamerpower", "mobile", "US", 15, now)
	if err != nil || !feed.AutoAutopilot {
		t.Fatal(err, feed)
	}
	added, err := s.UpsertFeedItems(ctx, feed, []db.FeedItem{{Title: "No destination", ExternalID: "zero"}}, now)
	if err != nil || len(added) != 1 || added[0].TopicID != "" {
		t.Fatal(err, added)
	}
	for _, status := range []string{"ACTIVE", "BANNED"} {
		limit := 1
		if status == "BANNED" {
			limit = 10
		}
		if _, err := s.CreateAccount(ctx, db.PlatformAccount{ID: "acc_" + fmt.Sprint(limit), BrandID: b.ID, Platform: "youtube", Handle: "@" + status, AccountStatus: status, MaxPostsPerDay: limit}, now); err != nil {
			t.Fatal(err)
		}
	}
	var round atomic.Int32
	round.Store(1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		target := r.URL.Query().Get("platform")
		n := round.Load()
		fmt.Fprintf(w, `[{"id":99,"title":"Stale %s","published_date":"2020-12-19"},{"id":%d,"title":"Fresh %s %d","published_date":"2026-12-22 03:00:00"}]`, target, n, target, n)
	}))
	defer srv.Close()
	p := Poller{Now: func() time.Time { return now }, GamerPowerBase: srv.URL, Client: srv.Client()}
	poll := func(wantAdded, wantPromoted int) {
		t.Helper()
		rep, err := p.PollAll(ctx, s, false, true)
		if err != nil || len(rep.Errors) > 0 || rep.Polled != 2 || rep.Added != wantAdded || rep.Promoted != wantPromoted {
			t.Fatalf("%+v %v", rep, err)
		}
	}
	poll(4, 1)
	topics, err := s.AutoTopics(ctx)
	if err != nil || len(topics) != 1 {
		t.Fatal(err, topics)
	}
	topic, err := s.GetTopic(ctx, topics[0].ID)
	if err != nil || !topic.AutopilotEnabled || !strings.HasPrefix(topic.Query, "Fresh") || topic.Language != b.Language {
		t.Fatal(err, topic)
	}
	if ok, err := s.CanRunTopic(ctx, topics[0], now); err != nil || !ok {
		t.Fatal(err, ok)
	}
	v, err := s.CreateTopicVideo(ctx, topic, "voice", "{}", now)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.MarkTopicRan(ctx, topic.ID, now); err != nil {
		t.Fatal(err)
	}
	if pending, err := s.AutoTopics(ctx); err != nil || len(pending) != 1 {
		t.Fatal("only unfinished topic would be skipped by RunAutoTopics", pending, err)
	}
	now = now.Add(20 * time.Minute)
	poll(0, 0)
	round.Add(1)
	now = now.Add(20 * time.Minute)
	poll(2, 0)
	now = now.Add(20 * time.Minute)
	round.Add(1)
	poll(2, 1)
	if ok, err := s.CanRunTopic(ctx, topics[0], now); err != nil || ok {
		t.Fatal(err, ok)
	}
	if unfinished, err := s.UnfinishedAutoVariants(ctx, now); err != nil || !unfinished[v.ID] {
		t.Fatal(err, unfinished)
	}
	topics, err = s.AutoTopics(ctx)
	if err != nil || len(topics) != 2 || topics[0].ID == topic.ID {
		t.Fatal(err, topics)
	}
	if ok, err := s.CanRunTopic(ctx, topics[0], now.AddDate(0, 0, 1)); err != nil || ok {
		t.Fatal(err, ok)
	}
	// A slot occupied by older work is not available for a new headline.
	now = now.AddDate(0, 0, 1)
	if _, _, err := s.CreateOrGetPublication(ctx, db.Publication{VariantID: v.ID, AccountID: "acc_1", Platform: "youtube", ScheduledAt: db.FormatTime(now)}, now); err != nil {
		t.Fatal(err)
	}
	checkCapacity := func(name string, want int) {
		t.Helper()
		items, err := s.UpsertFeedItems(ctx, feed, []db.FeedItem{{Title: name, ExternalID: name}, {Title: name + " more", ExternalID: name + "2"}}, now)
		if err != nil || len(items) != 2 {
			t.Fatal(err, items)
		}
		for i, it := range items {
			if (it.TopicID != "") != (i < want) {
				t.Fatal(name, items)
			}
		}
	}
	checkCapacity("reserved", 0)
	if _, err := s.Writer().Exec("UPDATE platform_accounts SET account_status='WARMING_UP',max_posts_per_day=8 WHERE id='acc_1'"); err != nil {
		t.Fatal(err)
	}
	now = now.AddDate(0, 0, 1)
	checkCapacity("gap", 0)
	now = now.AddDate(0, 0, 1)
	checkCapacity("ramp", 1)
}
