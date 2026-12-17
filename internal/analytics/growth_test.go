package analytics

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"farms/internal/db"
	"farms/internal/shield"
	"farms/migrations"
)

type notices []string

func (n *notices) Notify(_ context.Context, _, msg, _ string) { *n = append(*n, msg) }
func setup(t *testing.T) (*Collector, db.Topic, db.PlatformAccount) {
	t.Helper()
	ctx := context.Background()
	now := time.Now()
	root := t.TempDir()
	s, e := db.Open(filepath.Join(root, "data", "factory.db"))
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { s.Close() })
	if e = s.MigrateFS(ctx, migrations.FS); e != nil {
		t.Fatal(e)
	}
	b, e := s.CreateBrand(ctx, db.Brand{Slug: "test", Name: "Example", MarketCountry: "US", Language: "en-US", TargetTimezone: "Europe/Warsaw", Niche: "n"}, now)
	if e != nil {
		t.Fatal(e)
	}
	a, e := s.CreateAccount(ctx, db.PlatformAccount{Platform: "youtube", BrandID: b.ID, Handle: "@test"}, now)
	if e != nil {
		t.Fatal(e)
	}
	topic, e := s.CreateTopic(ctx, b.ID, "Game", nil, now)
	if e != nil {
		t.Fatal(e)
	}
	return &Collector{Root: root, Store: s, Lock: filepath.Join(root, "data", "factory.lock")}, topic, a
}
func TestChannelPolling(t *testing.T) {
	c, topic, _ := setup(t)
	s := c.Store
	ctx := context.Background()
	id, e := s.AddChannel(ctx, topic.BrandID, "https://youtube.com/@Example", 60)
	if e != nil {
		t.Fatal(e)
	}
	id2, e := s.AddChannel(ctx, topic.BrandID, "https://www.youtube.com/@example/videos", 15)
	if e != nil || id != id2 {
		t.Fatal(e)
	}
	if _, e = s.AddChannel(ctx, topic.BrandID, "https://youtube.com/@test?token=hidden", 5); e == nil {
		t.Fatal("unsafe URL")
	}
	calls := 0
	c.fetch = func(_ context.Context, mode, url string) (map[string]any, error) {
		calls++
		if mode != "channel" || url != "https://www.youtube.com/@example/videos" {
			t.Fatal(mode, url)
		}
		v := "https://www.youtube.com/watch?v=dQw4w9WgXcQ"
		return map[string]any{"videos": []any{v, v}}, nil
	}
	for range 2 {
		if e = c.Poll(ctx); e != nil {
			t.Fatal(e)
		}
	}
	sources, e := s.ListSources(ctx)
	if e != nil || len(sources) != 1 || calls != 1 {
		t.Fatal(e, len(sources), calls)
	}
}

func TestTopicSlots(t *testing.T) {
	c, topic, _ := setup(t)
	s := c.Store
	ctx := context.Background()
	ts, e := s.AutoTopics(ctx)
	if e != nil || len(ts) != 0 {
		t.Fatal("must be disabled")
	}
	if e = s.SetAutoTopic(ctx, topic.ID, true, 2, 8); e != nil {
		t.Fatal(e)
	}
	ts, e = s.AutoTopics(ctx)
	if e != nil || len(ts) != 1 {
		t.Fatal(e)
	}
	now := time.Date(2026, 3, 29, 1, 1, 0, 0, time.UTC)
	for i, want := range []bool{true, false, true, false} {
		at := now.Add([]time.Duration{0, time.Hour, 12 * time.Hour, 13 * time.Hour}[i])
		got, e := s.CanRunTopic(ctx, ts[0], at)
		if e != nil || got != want {
			t.Fatal(i, e, got)
		}
		if got {
			if e = s.MarkTopicRan(ctx, ts[0].ID, at); e != nil {
				t.Fatal(i, e)
			}
		}
	}
}
func TestHistoryFeedbackAndShield(t *testing.T) {
	c, topic, a := setup(t)
	s := c.Store
	ctx := context.Background()
	now := time.Now().UTC()
	var last string
	for i, n := range []int64{800, 700, 600, 400, 40, 20, 10} {
		old := now.Add(time.Duration(i-30) * time.Hour)
		v, e := s.CreateTopicVideo(ctx, topic, "voice", "{}", old)
		if e != nil {
			t.Fatal(e)
		}
		if e = s.AddTopicAngle(ctx, db.TopicAngle{TopicID: topic.ID, AngleTitle: fmt.Sprintf("angle%d", i), VariantID: v.ID}, old); e != nil {
			t.Fatal(e)
		}
		p, _, e := s.CreateOrGetPublication(ctx, db.Publication{VariantID: v.ID, AccountID: a.ID, Platform: a.Platform, ScheduledAt: db.FormatTime(old)}, old)
		if e != nil {
			t.Fatal(e)
		}
		if e = s.MarkPublicationExported(ctx, p.ID, old); e != nil {
			t.Fatal(e)
		}
		if e = s.ConfirmExport(ctx, p.ID, fmt.Sprintf("https://www.youtube.com/shorts/dQw4w9WgXc%d", i), "public", old); e != nil {
			t.Fatal(e)
		}
		last = p.ID
		if i == 6 {
			if e = s.SaveMetric(ctx, p.ID, db.Metric{Views: &n}, nil, old.Add(time.Hour)); e != nil {
				t.Fatal(e)
			}
			continue
		}
		if e = s.SaveMetric(ctx, p.ID, db.Metric{Views: &n}, nil, old.Add(24*time.Hour)); e != nil {
			t.Fatal(e)
		}
	}
	n := notices{}
	if e := shield.Check(ctx, s, &n, a.ID, 50, now); e != nil || len(n) > 0 {
		t.Fatal("early sample", e, n)
	}
	clicks := int64(23)
	if e := s.SaveMetric(ctx, last, db.Metric{}, &clicks, now); e != nil {
		t.Fatal(e)
	}
	c.Bot = &n
	c.Config.Extras = map[string]string{"SHADOWBAN_MIN_VIEWS": "50"}
	calls := 0
	c.fetch = func(context.Context, string, string) (map[string]any, error) {
		calls++
		if calls == 1 {
			return map[string]any{"view_count": float64(10), "comment_count": nil}, nil
		}
		if len(n) != 1 {
			t.Fatal("Shield alert must precede the next request")
		}
		return map[string]any{"view_count": float64(800)}, nil
	}
	if count, e := c.Collect(ctx); e != nil || count != 1 {
		t.Fatal(count, e)
	}
	if len(n) != 1 || !strings.Contains(n[0], "/reset "+a.ID) {
		t.Fatal(n)
	}
	stats, e := s.Stats(ctx)
	if e != nil || !strings.Contains(stats, "2570") || !strings.Contains(stats, "23") || !strings.Contains(stats, "COOLDOWN") {
		t.Fatal(stats, e)
	}
	feedback, e := s.Feedback(ctx, topic.BrandID)
	if e != nil {
		t.Fatal(e)
	}
	for i := range 7 {
		if strings.Contains(feedback, fmt.Sprintf("angle%d", i)) != (i < 3 || i >= 5) {
			t.Fatal(feedback)
		}
	}
	if s, e := s.Feedback(ctx, "another"); e != nil || s != "" {
		t.Fatal("cross-brand")
	}
	if e := shield.Check(ctx, s, &n, a.ID, 50, now.Add(49*time.Hour)); e != nil {
		t.Fatal(e)
	}
	if list, e := s.Health(ctx, a.ID); e != nil || list[0].Status != "HEALTHY" {
		t.Fatal("expiry", e)
	}
	if _, e := s.Writer().Exec("UPDATE platform_accounts SET health_status='COOLDOWN' WHERE id=?", a.ID); e != nil {
		t.Fatal(e)
	}
	if e := s.ResetHealth(ctx, a.ID, now); e != nil {
		t.Fatal(e)
	}
	if e := shield.Check(ctx, s, &n, a.ID, 50, now); e != nil || len(n) != 1 {
		t.Fatal(e, n)
	}
	h, e := s.Health(ctx, a.ID)
	if e != nil || h[0].Status != "HEALTHY" || h[0].Streak != 0 {
		t.Fatal(h, e)
	}
}
func TestMissingViews(t *testing.T) {
	for _, bad := range []any{nil, "0", -1, 3.2} {
		if _, e := parse(map[string]any{"view_count": bad}); e == nil {
			t.Fatal(bad)
		}
	}
	if v, e := parse(map[string]any{"view_count": 0}); e != nil || *v.Views != 0 || v.Likes != nil {
		t.Fatal(v, e)
	}
}

func seedPub(t *testing.T, s *db.Store, topic db.Topic, acc db.PlatformAccount, angle, vis, url string, pubAt time.Time) string {
	t.Helper()
	ctx := context.Background()
	v, err := s.CreateTopicVideo(ctx, topic, "voice", "{}", pubAt)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.AddTopicAngle(ctx, db.TopicAngle{TopicID: topic.ID, AngleTitle: angle, VariantID: v.ID}, pubAt); err != nil {
		t.Fatal(err)
	}
	p, _, err := s.CreateOrGetPublication(ctx, db.Publication{VariantID: v.ID, AccountID: acc.ID, Platform: acc.Platform, ScheduledAt: db.FormatTime(pubAt)}, pubAt)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.MarkPublicationExported(ctx, p.ID, pubAt); err != nil {
		t.Fatal(err)
	}
	if err := s.ConfirmExport(ctx, p.ID, url, vis, pubAt); err != nil {
		t.Fatal(err)
	}
	return p.ID
}

func TestAngleRanking24hAnd72hFallback(t *testing.T) {
	c, topic, acc := setup(t)
	s := c.Store
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Second)
	i64 := func(v int64) *int64 { return &v }

	// Post 1 ("angleA"): both 24h (300) and 72h (900) -> 24h sample must win.
	p1 := seedPub(t, s, topic, acc, "angleA", "public", "https://www.youtube.com/shorts/aaaaaaaaaa1", now.Add(-80*time.Hour))
	if err := s.SaveMetric(ctx, p1, db.Metric{Views: i64(300)}, nil, now.Add(-56*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveMetric(ctx, p1, db.Metric{Views: i64(900)}, nil, now.Add(-8*time.Hour)); err != nil {
		t.Fatal(err)
	}

	// Post 2 ("angleB"): missing 24h, has only 72h (500) -> 72h fallback used.
	p2 := seedPub(t, s, topic, acc, "angleB", "public", "https://www.youtube.com/shorts/bbbbbbbbbb2", now.Add(-80*time.Hour))
	if err := s.SaveMetric(ctx, p2, db.Metric{Views: i64(500)}, nil, now.Add(-8*time.Hour)); err != nil {
		t.Fatal(err)
	}

	// Post 3 ("angleB" under a second topic of same brand): has 24h (700) -> averages with p2's 72h (500) => 600, hours=48.
	topic2, err := s.CreateTopic(ctx, topic.BrandID, "Game2", nil, now.Add(-40*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	p3 := seedPub(t, s, topic2, acc, "angleB", "public", "https://www.youtube.com/shorts/bbbbbbbbbb3", now.Add(-30*time.Hour))
	if err := s.SaveMetric(ctx, p3, db.Metric{Views: i64(700)}, nil, now.Add(-6*time.Hour)); err != nil {
		t.Fatal(err)
	}

	// Post 4 ("angleB" under a third topic): private -> excluded from ranking.
	topic3, err := s.CreateTopic(ctx, topic.BrandID, "Game3", nil, now.Add(-40*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	p4 := seedPub(t, s, topic3, acc, "angleB", "private", "https://www.youtube.com/shorts/bbbbbbbbbb4", now.Add(-30*time.Hour))
	_, _ = s.Writer().Exec(`INSERT INTO publication_metrics(publication_id,views,collected_at,origin) VALUES(?,10000,?,'extractor')`, p4, db.FormatTime(now.Add(-6*time.Hour)))

	// Post 5 ("angleC"): only 2h sample (9999) -> excluded from 24-72h ranking.
	p5 := seedPub(t, s, topic, acc, "angleC", "public", "https://www.youtube.com/shorts/cccccccccc5", now.Add(-10*time.Hour))
	if err := s.SaveMetric(ctx, p5, db.Metric{Views: i64(9999)}, nil, now.Add(-8*time.Hour)); err != nil {
		t.Fatal(err)
	}

	scores, err := s.AngleScores(ctx, topic.BrandID)
	if err != nil {
		t.Fatal(err)
	}
	if len(scores) != 2 || scores[0].Title != "angleB" || scores[0].Views != 600 || scores[0].Samples != 2 || scores[0].Hours != 48 {
		t.Fatalf("unexpected top angle: %+v", scores)
	}
	if scores[1].Title != "angleA" || scores[1].Views != 300 || scores[1].Samples != 1 || scores[1].Hours != 24 {
		t.Fatalf("unexpected second angle: %+v", scores)
	}
	fb, err := s.Feedback(ctx, topic.BrandID)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(fb, "600 views at 48h, n=2") || !strings.Contains(fb, "300 views at 24h, n=1") || strings.Contains(fb, "angleC") {
		t.Fatalf("unexpected feedback: %s", fb)
	}
}

func TestCollectorProxyBackoffAndNullViews(t *testing.T) {
	c, topic, acc1 := setup(t)
	s := c.Store
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Second)

	if _, err := s.Writer().Exec(`UPDATE platform_accounts SET proxy_env_key='PROXY_YT_OK' WHERE id=?`, acc1.ID); err != nil {
		t.Fatal(err)
	}
	acc2, err := s.CreateAccount(ctx, db.PlatformAccount{Platform: "youtube", BrandID: topic.BrandID, Handle: "@badproxy"}, now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Writer().Exec(`UPDATE platform_accounts SET proxy_env_key='PROXY_MISSING' WHERE id=?`, acc2.ID); err != nil {
		t.Fatal(err)
	}

	c.Config.Extras = map[string]string{"PROXY_YT_OK": "http://u:p@127.0.0.1:8888", "SHADOWBAN_MIN_VIEWS": "50"}
	pZero := seedPub(t, s, topic, acc1, "zero", "public", "https://www.youtube.com/shorts/zzzzzzzzzz1", now.Add(-25*time.Hour))
	pNull := seedPub(t, s, topic, acc1, "null", "public", "https://www.youtube.com/shorts/nnnnnnnnnn2", now.Add(-26*time.Hour))
	pBadProxy := seedPub(t, s, topic, acc2, "badp", "public", "https://www.youtube.com/shorts/pppppppppp3", now.Add(-27*time.Hour))

	c.fetchProxy = func(_ context.Context, mode, url, proxy string) (map[string]any, error) {
		if mode != "metrics" || proxy != "http://u:p@127.0.0.1:8888" {
			t.Fatalf("unexpected mode=%s proxy=%q url=%s", mode, proxy, url)
		}
		if strings.HasSuffix(url, "zzzzzzzzzz1") {
			return map[string]any{"view_count": 0}, nil // explicit 0 views, missing likes/comments stay nil
		}
		return map[string]any{"like_count": 5}, nil // missing view_count must fail, never coerce to 0
	}

	count, err := c.Collect(ctx)
	if !errors.Is(err, ErrIncomplete) || count != 1 {
		t.Fatalf("expected ErrIncomplete and count=1, got count=%d err=%v", count, err)
	}

	var views int64
	var likes, comments *int64
	var checked string
	if err := s.Reader().QueryRow(`SELECT m.views,m.likes,m.comments,coalesce(p.metrics_checked_at,'')
		FROM publications p JOIN publication_metrics m ON m.publication_id=p.id WHERE p.id=?`, pZero).Scan(&views, &likes, &comments, &checked); err != nil {
		t.Fatal(err)
	}
	if views != 0 || likes != nil || comments != nil || checked == "" {
		t.Fatalf("unexpected pZero row: views=%d likes=%v comments=%v checked=%q", views, likes, comments, checked)
	}

	for _, id := range []string{pNull, pBadProxy} {
		var checkedAt, retryAt string
		var failures int
		if err := s.Reader().QueryRow(`SELECT coalesce(metrics_checked_at,''),coalesce(metrics_retry_at,''),metrics_failures FROM publications WHERE id=?`, id).Scan(&checkedAt, &retryAt, &failures); err != nil {
			t.Fatal(err)
		}
		if checkedAt != "" || retryAt == "" || failures != 1 {
			t.Fatalf("failed read %s must defer without updating metrics_checked_at: checked=%q retry=%q failures=%d", id, checkedAt, retryAt, failures)
		}
	}
}
