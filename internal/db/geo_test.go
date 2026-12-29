package db

import (
	"context"
	"slices"
	"testing"
	"time"

	"farms/internal/regions"
)

func geoSetup(t *testing.T) (*Store, time.Time) {
	t.Helper()
	s, _ := openMigratedTestStore(t)
	now := time.Date(2027, 1, 8, 0, 0, 0, 0, time.UTC)
	at := FormatTime(now.AddDate(0, 0, -6))
	execSeed(t, s, `INSERT INTO brands(id,slug,name,niche,language,market_country,created_at,updated_at)
 VALUES('brand_uk','britain','London','tech','en-GB','GB',?,?)`, at, at)
	execSeed(t, s, `INSERT INTO platform_accounts(id,brand_id,platform,handle,execution_mode,account_status,publish_mode,created_at,updated_at)
 VALUES('acct_uk','brand_uk','youtube','@britain','manual_outbox','ACTIVE','camoufox',?,?)`, at, at)
	execSeed(t, s, `INSERT INTO sources(id,url,origin_platform,external_id,status,created_at,updated_at)
 VALUES('source_uk','https://yt/1','youtube','ext1','CLIPPED',?,?)`, at, at)
	execSeed(t, s, `INSERT INTO source_clips(id,source_id,start_ms,end_ms,recipe_id,status,created_at,updated_at)
 VALUES('clip_uk','source_uk',1000,31000,'topic_autopilot','READY',?,?)`, at, at)
	execSeed(t, s, `INSERT INTO variants(id,clip_id,brand_id,recipe_id,language,status,created_at,updated_at)
 VALUES('var_uk','clip_uk','brand_uk','topic_autopilot','en-GB','READY',?,?)`, at, at)
	execSeed(t, s, `INSERT INTO publications(id,variant_id,account_id,platform,scheduled_at,status,created_at,updated_at)
 VALUES('pub_uk','var_uk','acct_uk','youtube',?,'SCHEDULED',?,?)`, at, at, at)
	return s, now
}

func TestGeoCatalogQueuesAndLateOperatorChanges(t *testing.T) {
	s, now := geoSetup(t)
	ctx := context.Background()
	policies, err := s.RegionPolicies(ctx)
	if err != nil || len(policies) != 4 {
		t.Fatal(policies, err)
	}
	for _, p := range policies {
		reg, ok := regions.Lookup(p.RegionCode)
		if !ok || reg.Status != "active" || !p.Enabled || p.Mode != "auto" || reg.ShortsSec != p.DefaultShortsFormat || reg.TikTokSec != p.DefaultTikTokFormat {
			t.Fatal(p)
		}
	}
	quota, err := s.ChannelQuota(ctx, "acct_uk", "manual")
	if err != nil || quota.RegionCode != "UK" || quota.FormatSec != 40 || quota.GlobalMode != "manual" {
		t.Fatal(quota, err)
	}
	due := func(n int) {
		t.Helper()
		rows, err := s.ListDueAutoPublications(ctx, "", "")
		if err != nil || len(rows) != n {
			t.Fatalf("expected %d, got %d: %v", n, len(rows), err)
		}
	}
	claim := func(want bool) {
		t.Helper()
		p := Publication{ID: "pub_uk", AccountID: "acct_uk", Platform: "youtube", Status: "SCHEDULED"}
		if err := s.Reader().QueryRowContext(ctx, "SELECT scheduled_at,caption_text FROM publications WHERE id=?", p.ID).Scan(&p.ScheduledAt, &p.CaptionText); err != nil {
			t.Fatal(err)
		}
		ok, err := s.ClaimDelivery(ctx, p, "public", "worker", now)
		if err != nil || ok != want {
			t.Fatal(ok, err)
		}
	}
	enabled := func(on bool) {
		t.Helper()
		if _, err := s.EditRegion(ctx, "UK", now, func(p *RegionPolicy) error { p.Enabled = on; return nil }); err != nil {
			t.Fatal(err)
		}
	}
	due(1)
	enabled(false)
	due(0)
	claim(false)
	enabled(true)
	_, err = s.EditChannelAllocation(ctx, "acct_uk", now, func(q *ChannelAllocation) error { q.LockFormatSec = 70; return nil })
	if err != nil {
		t.Fatal(err)
	}
	due(0)
	claim(false)
	execSeed(t, s, "UPDATE variants SET duration_preset='rewards_70s' WHERE id='var_uk'")
	due(1)
	claim(true)
}

func TestGeoRealSignalsAtYearBoundary(t *testing.T) {
	s, now := geoSetup(t)
	snap := func() AllocationSignals {
		t.Helper()
		p, err := s.PlanAllocation(context.Background(), now, "auto", AllocationPreview, func(*AllocationPlan) {})
		if err != nil || len(p.Channels) != 1 {
			t.Fatal(p, err)
		}
		return p.Channels[0].Signals
	}
	ts := FormatTime(now)
	execSeed(t, s, `UPDATE publications SET published_at=scheduled_at,status='PUBLISHED',tracker_origin='shop',
 studio_visibility='public',redirect_slug='link' WHERE id='pub_uk'`)
	execSeed(t, s, `INSERT INTO publication_metrics(publication_id,views,collected_at) VALUES
 ('pub_uk',72,?),('pub_uk',200,?),('pub_uk',900,?)`, FormatTime(now.Add(-72*time.Hour)), ts, FormatTime(now.Add(time.Hour)))
	execSeed(t, s, `INSERT INTO tracker_events VALUES
 ('shop',1,'link','click','c','c',0,?1,'approved'),('shop',2,'link','conversion','c','r1',380,?1,'approved'),
 ('shop',3,'link','conversion','c','r2',100,?1,'paid'),('shop',4,'link','refund','c','r2',100,?1,'refund')`, ts)
	execSeed(t, s, `INSERT INTO tracker_cursor VALUES('shop',4,?,0)`, ts)
	execSeed(t, s, `INSERT INTO platform_revenue VALUES('acct_uk','a','2026-12',3100),('acct_uk','b','2027-01',6200)`)
	execSeed(t, s, `INSERT INTO account_rates VALUES('acct_uk','2026-11',310,999),('acct_uk','2027-01',620,999)`)
	execSeed(t, s, `INSERT INTO llm_usage(id,at,model,local,cost_micro,success) VALUES(1,?,'model',0,1234,1),(2,?,'model',0,777,1)`, ts, FormatTime(now.AddDate(0, 0, -15)))
	execSeed(t, s, `INSERT INTO usage_share VALUES(1,'acct_uk',1234),(2,'acct_uk',777)`)
	m := snap()
	if m.Views != 200 || !slices.Equal(m.Views72, []int64{72}) || m.TrackerMicro != 3_800_000 ||
		m.PlatformMicro != 21_000_000 || m.ProxyMicro != 2_100_000 || m.LLMMicro != 1234 || m.TrackerIncomplete || m.UnknownCosts {
		t.Fatal(m)
	}
	execSeed(t, s, "UPDATE tracker_cursor SET synced_at=?", FormatTime(now.Add(-3*time.Hour)))
	execSeed(t, s, "UPDATE platform_accounts SET proxy_env_key='PROXY_TEST'")
	execSeed(t, s, "DELETE FROM account_rates WHERE month<'2027-01'")
	if m = snap(); !m.TrackerIncomplete || !m.UnknownCosts {
		t.Fatal(m)
	}
	execSeed(t, s, "UPDATE publications SET studio_visibility='private'")
	if m = snap(); m.Views != 0 || len(m.Views72) != 0 || m.TrackerMicro != 0 {
		t.Fatal(m)
	}
}
