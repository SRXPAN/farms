package db

import (
	"context"
	"database/sql"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

// An existing farm upgrades without losing data: growth P3 by default, own_product P2 where the
// brand already sells, so a channel that carried a CTA yesterday still carries it.
func TestMissionMigrationKeepsSellingChannels(t *testing.T) {
	ctx := context.Background()
	dir := filepath.Join("..", "..", "migrations")
	old, all := fstest.MapFS{}, fstest.MapFS{}
	names, err := fs.Glob(os.DirFS(dir), "*.sql")
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range names {
		raw, err := os.ReadFile(filepath.Join(dir, n))
		if err != nil {
			t.Fatal(err)
		}
		all[n] = &fstest.MapFile{Data: raw}
		if n < "0025" {
			old[n] = &fstest.MapFile{Data: raw}
		}
	}
	s, err := Open(filepath.Join(t.TempDir(), "factory.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.MigrateFS(ctx, old); err != nil {
		t.Fatal(err)
	}
	const ts = "2026-12-01T10:00:00.000Z"
	execSeed(t, s, `INSERT INTO brands(id,slug,name,niche,language,market_country,cta_text,created_at,updated_at)
 VALUES('b_sell','sell','Sell','tech','en-US','US','Get the app',?1,?1),('b_plain','plain','Plain','tech','en-US','US','',?1,?1)`, ts)
	execSeed(t, s, `INSERT INTO platform_accounts(id,brand_id,platform,handle,execution_mode,account_status,proxy_env_key,created_at,updated_at)
 VALUES('a_sell','b_sell','youtube','@sell','manual_outbox','ACTIVE','',?1,?1),
       ('a_plain','b_plain','tiktok','@plain','browser','ACTIVE','PROXY_US_1',?1,?1)`, ts)
	if err := s.MigrateFS(ctx, all); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]string{"a_sell": "own_product/2", "a_plain": "growth/3"} {
		m, err := s.ChannelMission(ctx, id)
		got := m.Mission + "/" + string(rune('0'+m.Priority))
		if err != nil || got != want || m.BaseMission != m.Mission || m.Overlay != "" {
			t.Fatalf("%s: %+v %v, want %s", id, m, err, want)
		}
	}
	if st, err := s.ProxyStatus(ctx, "PROXY_US_1"); err != nil || st != ProxyActive {
		t.Fatal(st, err)
	}
}

func missionSetup(t *testing.T) (*Store, time.Time) {
	t.Helper()
	s, now := geoSetup(t)
	execSeed(t, s, `UPDATE platform_accounts SET proxy_env_key='PROXY_UK_1', session_status='ACTIVE' WHERE id='acct_uk'`)
	return s, now
}

func TestMissionDefaultsAndOwnerOverride(t *testing.T) {
	s, now := missionSetup(t)
	ctx := context.Background()
	m, err := s.SetChannelMission(ctx, "acct_uk", MissionInput{BaseMission: MissionWarmup}, now)
	if err != nil || m.Mission != MissionWarmup || m.Priority != 4 {
		t.Fatal(m, err)
	}
	m, err = s.SetChannelMission(ctx, "acct_uk", MissionInput{BaseMission: MissionOwnProduct, BasePriority: 1}, now)
	if err != nil || m.Mission != MissionOwnProduct || m.Priority != 1 || m.BasePriority != 1 {
		t.Fatal(m, err)
	}
	if _, err = s.SetChannelMission(ctx, "acct_uk", MissionInput{BaseMission: "ads"}, now); err == nil {
		t.Fatal("unknown mission accepted")
	}
	events, err := s.ListChannelEvents(ctx, "acct_uk", 10)
	if err != nil || len(events) != 2 || events[0].Kind != "mission" || !strings.Contains(events[0].Message, "P1") {
		t.Fatal(events, err)
	}
}

func publish(t *testing.T, s *Store, id string, now time.Time) {
	t.Helper()
	execSeed(t, s, `UPDATE publications SET status='PUBLISHED', published_at=?1, updated_at=?1 WHERE id=?2`, FormatTime(now), id)
}

func newPublication(t *testing.T, s *Store, id string, idx int, now time.Time) {
	t.Helper()
	ts := FormatTime(now)
	execSeed(t, s, `INSERT INTO source_clips(id,source_id,start_ms,end_ms,recipe_id,status,created_at,updated_at)
 VALUES(?1,'source_uk',?2,?2+30000,'topic_autopilot','READY',?3,?3)`, "clip_"+id, 200000+idx*40000, ts)
	execSeed(t, s, `INSERT INTO variants(id,clip_id,brand_id,recipe_id,language,status,created_at,updated_at)
 VALUES(?1,?2,'brand_uk','topic_autopilot','en-GB','READY',?3,?3)`, "var_"+id, "clip_"+id, ts)
	if _, _, err := s.CreateOrGetPublication(context.Background(), Publication{ID: id, VariantID: "var_" + id, AccountID: "acct_uk",
		Platform: "youtube", CaptionText: "Base caption", ScheduledAt: ts}, now); err != nil {
		t.Fatal(err)
	}
}

// A campaign on a growth channel takes P1, stamps every N-th new publication with the client CTA,
// counts deliveries on any path to PUBLISHED and hands the channel back to growth at the target.
func TestCampaignStampsCountsAndReturnsToBaseMission(t *testing.T) {
	s, now := missionSetup(t)
	ctx := context.Background()
	two := 2
	c, err := s.StartCampaign(ctx, "acct_uk", CampaignInput{ClientName: "Acme", CTAText: "Try Acme", OfferURL: "https://acme.example/x",
		EveryN: 2, Target: &two}, now)
	if err != nil || c.ReturnMission != MissionGrowth {
		t.Fatal(c, err)
	}
	if m, _ := s.ChannelMission(ctx, "acct_uk"); m.Mission != MissionClientOrder || m.Priority != 1 || m.Overlay != "campaign" {
		t.Fatal(m)
	}
	if _, err = s.StartCampaign(ctx, "acct_uk", CampaignInput{ClientName: "B", CTAText: "x", Target: &two}, now); err == nil {
		t.Fatal("second active campaign accepted")
	}
	for i, id := range []string{"p1", "p2", "p3", "p4"} {
		newPublication(t, s, id, i, now.Add(time.Duration(i)*time.Minute))
	}
	stamped := map[string]string{}
	rows, err := s.Reader().Query(`SELECT id, coalesce(campaign_id,''), caption_text FROM publications WHERE id IN ('p1','p2','p3','p4')`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var id, camp, caption string
		if err := rows.Scan(&id, &camp, &caption); err != nil {
			t.Fatal(err)
		}
		if camp != "" {
			stamped[id] = caption
		}
	}
	rows.Close()
	if len(stamped) != 2 || !strings.HasSuffix(stamped["p2"], "Try Acme https://acme.example/x") || stamped["p4"] == "" {
		t.Fatalf("every 2nd publication must carry the CTA: %v", stamped)
	}
	publish(t, s, "p1", now)
	publish(t, s, "p2", now.Add(time.Minute))
	if cur, _ := s.ActiveCampaign(ctx, "acct_uk"); cur == nil || cur.Delivered != 1 {
		t.Fatal("one delivered integration expected", cur)
	}
	publish(t, s, "p4", now.Add(2*time.Minute))
	if cur, _ := s.ActiveCampaign(ctx, "acct_uk"); cur != nil {
		t.Fatal("campaign must end at its target", cur)
	}
	if m, _ := s.ChannelMission(ctx, "acct_uk"); m.Mission != MissionGrowth || m.Priority != 3 || m.Overlay != "" {
		t.Fatal("channel must return to growth P3", m)
	}
	events, _ := s.ListChannelEvents(ctx, "acct_uk", 5)
	if len(events) == 0 || events[0].Kind != "campaign_end" || !strings.Contains(events[0].Message, "2 з 2") {
		t.Fatal(events)
	}
}

func TestCampaignDeadlineExpires(t *testing.T) {
	s, now := missionSetup(t)
	ctx := context.Background()
	if _, err := s.StartCampaign(ctx, "acct_uk", CampaignInput{ClientName: "Acme", CTAText: "Try", EndsAt: "2027-01-09"}, now); err != nil {
		t.Fatal(err)
	}
	if n, err := s.ExpireCampaigns(ctx, now.Add(24*time.Hour)); err != nil || n != 0 {
		t.Fatal("ends at the end of the day in the brand timezone", n, err)
	}
	if n, err := s.ExpireCampaigns(ctx, now.Add(49*time.Hour)); err != nil || n != 1 {
		t.Fatal(n, err)
	}
	if m, _ := s.ChannelMission(ctx, "acct_uk"); m.Mission != MissionGrowth {
		t.Fatal(m)
	}
	if _, err := s.StartCampaign(ctx, "acct_uk", CampaignInput{ClientName: "Acme", CTAText: "Try"}, now); err == nil {
		t.Fatal("a campaign needs a target or a deadline")
	}
}

// A channel created after the upgrade follows the same rule as the migration, and a brand whose
// live channels are all growth or warmup makes only organic videos (a CTA video would have no destination).
func TestNewChannelMissionAndBrandSells(t *testing.T) {
	s, now := missionSetup(t)
	ctx := context.Background()
	if sells, err := s.BrandSells(ctx, "brand_uk"); err != nil || sells {
		t.Fatal("growth-only brand must stay organic", sells, err)
	}
	execSeed(t, s, `UPDATE brands SET cta_text='Get the app' WHERE id='brand_uk'`)
	a, err := s.CreateAccount(ctx, PlatformAccount{BrandID: "brand_uk", Platform: "tiktok", Handle: "@uk_tt"}, now)
	if err != nil {
		t.Fatal(err)
	}
	if m, _ := s.ChannelMission(ctx, a.ID); m.Mission != MissionOwnProduct || m.Priority != 2 {
		t.Fatal("a new channel of a selling brand starts as own_product P2", m)
	}
	if sells, err := s.BrandSells(ctx, "brand_uk"); err != nil || !sells {
		t.Fatal(sells, err)
	}
	execSeed(t, s, `UPDATE platform_accounts SET mission='warmup' WHERE id=?`, a.ID)
	if sells, _ := s.BrandSells(ctx, "brand_uk"); sells {
		t.Fatal("a channel warming up does not sell")
	}
}

// The analytics studio's Shield floor reaches the check: the brand value wins, the farm default
// applies to brands that never saved studio settings.
func TestShieldMinViewsFollowsBrandStudio(t *testing.T) {
	s, _ := missionSetup(t)
	ctx := context.Background()
	if v, err := s.ShieldMinViews(ctx, "acct_uk", 50); err != nil || v != 50 {
		t.Fatal("no studio row: farm default", v, err)
	}
	execSeed(t, s, `INSERT INTO studio_brand_settings(brand_id, shield_min_views, updated_at) VALUES('brand_uk', 7, '2027-01-01T00:00:00.000Z')`)
	if v, err := s.ShieldMinViews(ctx, "acct_uk", 50); err != nil || v != 7 {
		t.Fatal("brand studio value must win", v, err)
	}
}

// Every way into warmup stamps its start, so the ramp ends; graduation keeps a signed-in session.
func TestWarmupStartIsStampedAndGraduationKeepsSession(t *testing.T) {
	s, now := missionSetup(t)
	ctx := context.Background()
	execSeed(t, s, `UPDATE platform_accounts SET account_status='WARMING_UP', warmup_started_at=NULL WHERE id='acct_uk'`)
	var started sql.NullString
	if err := s.Reader().QueryRow(`SELECT warmup_started_at FROM platform_accounts WHERE id='acct_uk'`).Scan(&started); err != nil || !started.Valid {
		t.Fatal("entering warmup must stamp its start", started, err)
	}
	execSeed(t, s, `UPDATE platform_accounts SET session_status='ACTIVE' WHERE id='acct_uk'`)
	if err := s.GraduateWarmupAccount(ctx, "acct_uk", now); err != nil {
		t.Fatal(err)
	}
	var status, session string
	if err := s.Reader().QueryRow(`SELECT account_status, session_status FROM platform_accounts WHERE id='acct_uk'`).Scan(&status, &session); err != nil ||
		status != "ACTIVE" || session != "ACTIVE" {
		t.Fatal("graduation keeps the session", status, session, err)
	}
}

// A clone and its CREATED record are one transaction: a second pass for the same hit and brand
// is rolled back instead of leaving an untracked duplicate variant.
func TestCloneRecordedWithItsVariant(t *testing.T) {
	s, now := missionSetup(t)
	ctx := context.Background()
	execSeed(t, s, `INSERT INTO brands(id,slug,name,niche,language,market_country,created_at,updated_at)
 VALUES('brand_de','de','DE','tech','de-DE','DE',?1,?1)`, FormatTime(now))
	topic, err := s.CreateTopic(ctx, "brand_de", "Neue Stadt", nil, now)
	if err != nil {
		t.Fatal(err)
	}
	replica := func() *VariantReplication {
		return &VariantReplication{SourcePublicationID: "pub_uk", SourceVariantID: "var_uk", TargetBrandID: "brand_de", TargetLanguage: "de-DE"}
	}
	first := replica()
	v, err := s.CreateStoryboard(ctx, topic, Storyboard{Script: `{"scenes":[]}`, Preset: "short_40s", Replica: first}, now)
	if err != nil || first.Status != "CREATED" || first.TargetVariantID != v.ID {
		t.Fatal(first, err)
	}
	count := func() (n int) {
		_ = s.Reader().QueryRow(`SELECT count(*) FROM variants WHERE brand_id='brand_de'`).Scan(&n)
		return n
	}
	if _, err := s.CreateStoryboard(ctx, topic, Storyboard{Script: `{"scenes":[]}`, Preset: "short_40s", Replica: replica()}, now.Add(time.Minute)); !errors.Is(err, ErrReplicaTaken) {
		t.Fatal("a second clone of the same hit must be refused", err)
	}
	if count() != 1 {
		t.Fatal("the refused clone must not leave a variant behind", count())
	}
}
