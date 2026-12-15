package analytics

import (
	"context"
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
		got, e := s.ReserveTopic(ctx, ts[0], now.Add([]time.Duration{0, time.Hour, 12 * time.Hour, 13 * time.Hour}[i]))
		if e != nil || got != want {
			t.Fatal(i, e, got)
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
		old := now.Add(time.Duration(i-40) * time.Hour)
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
		if e = s.SaveMetric(ctx, p.ID, db.Metric{Views: &n}, nil, now); e != nil {
			t.Fatal(e)
		}
		checked := now
		if i == 0 {
			checked = now.Add(-7 * time.Hour) // due after the never-checked newest post
		}
		if e = s.MarkCheck(ctx, p.ID, checked); e != nil {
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
	if count, e := c.Collect(ctx); e != nil || count != 2 {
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
