package shield_test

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

type alertMsg struct {
	key, body string
}

type mockAlerts struct {
	msgs []alertMsg
}

func (m *mockAlerts) Notify(_ context.Context, key, body, _ string) {
	m.msgs = append(m.msgs, alertMsg{key: key, body: body})
}

func i64(v int64) *int64 { return &v }

func openShieldTestStore(t *testing.T) (*db.Store, db.Topic, db.PlatformAccount) {
	t.Helper()
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Second)
	s, err := db.Open(filepath.Join(t.TempDir(), "factory.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	if err := s.MigrateFS(ctx, migrations.FS); err != nil {
		t.Fatal(err)
	}
	b, err := s.CreateBrand(ctx, db.Brand{Slug: "sh", Name: "Shield", MarketCountry: "US", Language: "en-US", TargetTimezone: "UTC", Niche: "n"}, now)
	if err != nil {
		t.Fatal(err)
	}
	acc, err := s.CreateAccount(ctx, db.PlatformAccount{Platform: "youtube", BrandID: b.ID, Handle: "@shield"}, now)
	if err != nil {
		t.Fatal(err)
	}
	topic, err := s.CreateTopic(ctx, b.ID, "Topic", nil, now)
	if err != nil {
		t.Fatal(err)
	}
	return s, topic, acc
}

func seedPublicPost(t *testing.T, s *db.Store, topic db.Topic, acc db.PlatformAccount, idx int, pubAt time.Time, views24 *int64, failures int) string {
	t.Helper()
	ctx := context.Background()
	v, err := s.CreateTopicVideo(ctx, topic, "voice", "{}", pubAt)
	if err != nil {
		t.Fatal(err)
	}
	p, _, err := s.CreateOrGetPublication(ctx, db.Publication{VariantID: v.ID, AccountID: acc.ID, Platform: acc.Platform, ScheduledAt: db.FormatTime(pubAt)}, pubAt)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.MarkPublicationExported(ctx, p.ID, pubAt); err != nil {
		t.Fatal(err)
	}
	url := fmt.Sprintf("https://www.youtube.com/shorts/shield%05d", idx)
	if err := s.ConfirmExport(ctx, p.ID, url, "public", pubAt); err != nil {
		t.Fatal(err)
	}
	if views24 != nil {
		if err := s.SaveMetric(ctx, p.ID, db.Metric{Views: views24}, nil, pubAt.Add(24*time.Hour)); err != nil {
			t.Fatal(err)
		}
	}
	if failures > 0 {
		if _, err := s.Writer().Exec(`UPDATE publications SET metrics_failures=? WHERE id=?`, failures, p.ID); err != nil {
			t.Fatal(err)
		}
	}
	return p.ID
}

func accountState(t *testing.T, s *db.Store, accID string, now time.Time) db.AccountHealth {
	t.Helper()
	ins, err := s.Insights(context.Background(), now)
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range ins.Accounts {
		if a.ID == accID {
			return a
		}
	}
	t.Fatalf("account %s not found in insights", accID)
	return db.AccountHealth{}
}

func TestAdaptiveMedianBaselineVsChannelHistory(t *testing.T) {
	s, topic, acc := openShieldTestStore(t)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Second)

	// 4 baseline posts for a small established channel: [20, 40, 60, 80] -> median=50, threshold=12.
	for i, v := range []int64{20, 80, 40, 60} {
		seedPublicPost(t, s, topic, acc, i, now.Add(-time.Duration(200-i*10)*time.Hour), i64(v), 0)
	}
	// 3 recent posts above channel threshold (12) even though below startup floor (500).
	for i, v := range []int64{15, 20, 25} {
		seedPublicPost(t, s, topic, acc, 10+i, now.Add(-time.Duration(100-i*10)*time.Hour), i64(v), 0)
	}

	alerts := &mockAlerts{}
	if err := shield.Check(ctx, s, alerts, acc.ID, 500, now); err != nil {
		t.Fatal(err)
	}
	st := accountState(t, s, acc.ID, now)
	if st.Health != "HEALTHY" || st.Reason != "NORMAL" || st.Streak != 0 || len(alerts.msgs) != 0 {
		t.Fatalf("unexpected state: %+v alerts=%v", st, alerts.msgs)
	}
	if st.Baseline == nil || *st.Baseline != 50 || st.Threshold == nil || *st.Threshold != 12 {
		t.Fatalf("expected median=50 threshold=12, got baseline=%v threshold=%v", st.Baseline, st.Threshold)
	}
}

func TestTwoLowReachSuspectedWithoutCooldown(t *testing.T) {
	s, topic, acc := openShieldTestStore(t)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Second)

	for i := range 4 {
		seedPublicPost(t, s, topic, acc, i, now.Add(-time.Duration(200-i*10)*time.Hour), i64(1000), 0)
	}
	// Oldest of recent 3 is healthy (500), newest 2 are low (<250).
	seedPublicPost(t, s, topic, acc, 10, now.Add(-90*time.Hour), i64(500), 0)
	seedPublicPost(t, s, topic, acc, 11, now.Add(-70*time.Hour), i64(50), 0)
	seedPublicPost(t, s, topic, acc, 12, now.Add(-50*time.Hour), i64(40), 0)

	alerts := &mockAlerts{}
	if err := shield.Check(ctx, s, alerts, acc.ID, 50, now); err != nil {
		t.Fatal(err)
	}
	st := accountState(t, s, acc.ID, now)
	if st.Health != "SHADOWBAN_SUSPECTED" || st.Reason != "LOW_REACH" || st.Streak != 2 || st.Until != "" {
		t.Fatalf("expected SHADOWBAN_SUSPECTED without COOLDOWN, got %+v", st)
	}
	if len(alerts.msgs) != 0 {
		t.Fatalf("expected no alert on suspected state, got %+v", alerts.msgs)
	}
}

func TestThreeLowReachTriggersCooldownAndAlert(t *testing.T) {
	s, topic, acc := openShieldTestStore(t)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Second)

	for i := range 4 {
		seedPublicPost(t, s, topic, acc, i, now.Add(-time.Duration(200-i*10)*time.Hour), i64(1000), 0)
	}
	for i, v := range []int64{50, 40, 30} {
		seedPublicPost(t, s, topic, acc, 10+i, now.Add(-time.Duration(90-i*10)*time.Hour), i64(v), 0)
	}

	alerts := &mockAlerts{}
	if err := shield.Check(ctx, s, alerts, acc.ID, 50, now); err != nil {
		t.Fatal(err)
	}
	st := accountState(t, s, acc.ID, now)
	if st.Health != "COOLDOWN" || st.Reason != "LOW_REACH" || st.Streak != 3 || st.Until == "" {
		t.Fatalf("expected COOLDOWN, got %+v", st)
	}
	if len(alerts.msgs) != 1 || alerts.msgs[0].key != "shield:"+acc.ID || !strings.Contains(alerts.msgs[0].body, "/reset "+acc.ID) {
		t.Fatalf("expected telegram shield alert, got %+v", alerts.msgs)
	}
}

func TestCollectorOutageImmunityNeverPauses(t *testing.T) {
	s, topic, acc := openShieldTestStore(t)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Second)

	for i := range 4 {
		seedPublicPost(t, s, topic, acc, i, now.Add(-time.Duration(200-i*10)*time.Hour), i64(1000), 0)
	}
	// 3 low-reach posts, but one has metrics_failures > 0 -> collector outage immunity.
	seedPublicPost(t, s, topic, acc, 10, now.Add(-90*time.Hour), i64(10), 0)
	seedPublicPost(t, s, topic, acc, 11, now.Add(-70*time.Hour), i64(10), 1)
	seedPublicPost(t, s, topic, acc, 12, now.Add(-50*time.Hour), i64(10), 0)

	alerts := &mockAlerts{}
	if err := shield.Check(ctx, s, alerts, acc.ID, 50, now); err != nil {
		t.Fatal(err)
	}
	st := accountState(t, s, acc.ID, now)
	if st.Health != "HEALTHY" || st.Reason != "COLLECTOR_ERROR" || st.Until != "" || len(alerts.msgs) != 0 {
		t.Fatalf("expected COLLECTOR_ERROR immunity, got %+v alerts=%v", st, alerts.msgs)
	}
}

func TestMissing24hSampleBreaksStreak(t *testing.T) {
	s, topic, acc := openShieldTestStore(t)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Second)

	for i := range 4 {
		seedPublicPost(t, s, topic, acc, i, now.Add(-time.Duration(200-i*10)*time.Hour), i64(1000), 0)
	}
	// Oldest of recent 3 is low (50), middle has NO 24h sample, newest is low (50).
	seedPublicPost(t, s, topic, acc, 10, now.Add(-90*time.Hour), i64(50), 0)
	seedPublicPost(t, s, topic, acc, 11, now.Add(-70*time.Hour), nil, 0)
	seedPublicPost(t, s, topic, acc, 12, now.Add(-50*time.Hour), i64(50), 0)

	alerts := &mockAlerts{}
	if err := shield.Check(ctx, s, alerts, acc.ID, 50, now); err != nil {
		t.Fatal(err)
	}
	st := accountState(t, s, acc.ID, now)
	if st.Health != "HEALTHY" || st.Reason != "MISSING_24H" || st.Streak != 1 || len(alerts.msgs) != 0 {
		t.Fatalf("expected MISSING_24H breaking streak to 1, got %+v alerts=%v", st, alerts.msgs)
	}
}
