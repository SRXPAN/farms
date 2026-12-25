package db

import (
	"context"
	"database/sql"
	"strings"
	"testing"
	"time"
)

// mgChannel adds a camoufox YouTube channel of brand_uk with a fixed queue priority.
func mgChannel(t *testing.T, s *Store, id, handle string, prio int, at string) {
	t.Helper()
	execSeed(t, s, `INSERT INTO platform_accounts(id,brand_id,platform,handle,execution_mode,account_status,publish_mode,created_at,updated_at)
 VALUES(?1,'brand_uk','youtube',?2,'manual_outbox','ACTIVE','camoufox',?3,?3)`, id, handle, at)
	execSeed(t, s, `UPDATE platform_accounts SET priority=?1, base_priority=?1 WHERE id=?2`, prio, id)
}

// mgVideo adds a READY brand_uk video var_<id> in lang; targets is its geo_targets JSON or "".
func mgVideo(t *testing.T, s *Store, id string, idx int, lang, targets, at string) {
	t.Helper()
	execSeed(t, s, `INSERT INTO source_clips(id,source_id,start_ms,end_ms,recipe_id,status,created_at,updated_at)
 VALUES(?1,'source_uk',?2,?2+30000,'topic_autopilot','READY',?3,?3)`, "clip_"+id, 500000+idx*40000, at)
	execSeed(t, s, `INSERT INTO variants(id,clip_id,brand_id,recipe_id,language,status,geo_targets,created_at,updated_at)
 VALUES(?1,?2,'brand_uk','topic_autopilot',?3,'READY',nullif(?4,''),?5,?5)`, "var_"+id, "clip_"+id, lang, targets, at)
}

func mgPub(t *testing.T, s *Store, id, variant, account, at string) {
	t.Helper()
	execSeed(t, s, `INSERT INTO publications(id,variant_id,account_id,platform,scheduled_at,status,created_at,updated_at)
 VALUES(?1,?2,?3,'youtube',?4,'SCHEDULED',?4,?4)`, id, variant, account, at)
}

// mgOrder keeps the ids of the test channels (containing "q") in list order.
func mgOrder(ids []string) string {
	var out []string
	for _, id := range ids {
		if i := strings.Index(id, "q"); i >= 0 && strings.Contains(id, "_q") {
			out = append(out, id[i:])
		}
	}
	return strings.Join(out, ",")
}

func mgStatus(t *testing.T, s *Store, pubID string) (status, code, reason string) {
	t.Helper()
	if err := s.Reader().QueryRow(`SELECT status, coalesce(error_code,''), coalesce(error_reason,'') FROM publications WHERE id=?`, pubID).
		Scan(&status, &code, &reason); err != nil {
		t.Fatal(err)
	}
	return status, code, reason
}

func mgEvents(t *testing.T, s *Store, kind string) []ChannelEvent {
	t.Helper()
	all, err := s.ListChannelEvents(context.Background(), "", 200)
	if err != nil {
		t.Fatal(err)
	}
	var out []ChannelEvent
	for _, e := range all {
		if e.Kind == kind {
			out = append(out, e)
		}
	}
	return out
}

// Every queue takes P1 first and keeps FIFO inside a priority, even when the P4 job is the oldest.
func TestQueuesTakeHigherPriorityFirst(t *testing.T) {
	s, now := geoSetup(t)
	ctx := context.Background()
	for i, c := range []struct {
		id   string
		prio int
	}{{"q4", 4}, {"q1", 1}, {"q3", 3}, {"q2", 2}} {
		at := FormatTime(now.Add(-time.Duration(4-i) * time.Hour))
		acct := "acct_" + c.id
		mgChannel(t, s, acct, "@"+c.id, c.prio, at)
		mgVideo(t, s, c.id, i, "en-GB", `["`+acct+`"]`, at)
		mgPub(t, s, "pub_"+c.id, "var_"+c.id, acct, at)
	}
	const want = "q1,q2,q3,q4"
	due, err := s.ListDueAutoPublications(ctx, "", "")
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, d := range due {
		ids = append(ids, d.Detail.ID)
	}
	if got := mgOrder(ids); got != want {
		t.Fatalf("ListDueAutoPublications order %s, want %s", got, want)
	}
	list := func(rows []PublicationDetail, err error) string {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		var ids []string
		for _, r := range rows {
			ids = append(ids, r.ID)
		}
		return mgOrder(ids)
	}
	if got := list(s.ListBrowserPublications(ctx, "SCHEDULED")); got != want {
		t.Fatalf("browser queue order %s, want %s", got, want)
	}
	execSeed(t, s, `UPDATE platform_accounts SET publish_mode='manual_outbox' WHERE id GLOB 'acct_q*'`)
	if got := list(s.ListOutboxPublications(ctx, "SCHEDULED")); got != want {
		t.Fatalf("outbox queue order %s, want %s", got, want)
	}
	videos := func() string {
		t.Helper()
		vars, err := s.ListVariantsByStatus(ctx, "READY", now)
		if err != nil {
			t.Fatal(err)
		}
		var ids []string
		for _, v := range vars {
			ids = append(ids, v.ID)
		}
		return mgOrder(ids)
	}
	if got := videos(); got != want {
		t.Fatalf("video queue order %s, want %s", got, want)
	}
	// A banned destination no longer pulls its video forward: without a live channel it is P4, FIFO.
	execSeed(t, s, `UPDATE platform_accounts SET account_status='BANNED' WHERE id='acct_q1'`)
	if got := videos(); got != "q2,q3,q4,q1" {
		t.Fatalf("video queue after ban %s", got)
	}
}

// Autopilot topics run for the brand with the most urgent live channel first.
func TestAutoTopicsFollowChannelPriority(t *testing.T) {
	s, now := geoSetup(t)
	ctx := context.Background()
	at := FormatTime(now)
	execSeed(t, s, `INSERT INTO brands(id,slug,name,niche,language,market_country,created_at,updated_at)
 VALUES('brand_us','usa','Austin','tech','en-US','US',?1,?1)`, at)
	execSeed(t, s, `INSERT INTO platform_accounts(id,brand_id,platform,handle,execution_mode,account_status,created_at,updated_at)
 VALUES('acct_us','brand_us','youtube','@austin','manual_outbox','ACTIVE',?1,?1)`, at)
	execSeed(t, s, `UPDATE platform_accounts SET priority=1 WHERE id='acct_us'`)
	execSeed(t, s, `INSERT INTO topics(id,brand_id,query,language,status,created_at,updated_at)
 VALUES('top_a','brand_uk','A','en-GB','READY',?1,?1),('top_b','brand_us','B','en-US','READY',?1,?1)`, at)
	execSeed(t, s, `UPDATE topics SET autopilot_enabled=1`)
	order := func() string {
		t.Helper()
		list, err := s.AutoTopics(ctx)
		if err != nil {
			t.Fatal(err)
		}
		var ids []string
		for _, tp := range list {
			ids = append(ids, tp.ID)
		}
		return strings.Join(ids, ",")
	}
	if got := order(); got != "top_b,top_a" {
		t.Fatalf("P1 brand first, got %s", got)
	}
	execSeed(t, s, `UPDATE platform_accounts SET account_status='BANNED' WHERE id='acct_us'`)
	if got := order(); got != "top_a,top_b" {
		t.Fatalf("a brand without live channels is P4, got %s", got)
	}
}

// A video of another brand, language or target list never reaches the channel: the job goes to
// manual review with a journal line. A dry run only reports the verdict.
func TestPublicationGuardRejectsForeignVideos(t *testing.T) {
	s, now := geoSetup(t)
	ctx := context.Background()
	at := FormatTime(now)
	execSeed(t, s, `INSERT INTO brands(id,slug,name,niche,language,market_country,created_at,updated_at)
 VALUES('brand_de','germany','Berlin','tech','de-DE','DE',?1,?1)`, at)
	execSeed(t, s, `INSERT INTO platform_accounts(id,brand_id,platform,handle,execution_mode,account_status,publish_mode,created_at,updated_at)
 VALUES('acct_de','brand_de','youtube','@berlin','manual_outbox','ACTIVE','camoufox',?1,?1)`, at)
	mgVideo(t, s, "lang", 1, "uk-UA", "", at)
	mgVideo(t, s, "geo", 2, "en", `["acct_other"]`, at)
	mgVideo(t, s, "ok", 3, "EN", "", at)
	mgPub(t, s, "pub_brand", "var_uk", "acct_de", at)
	mgPub(t, s, "pub_lang", "var_lang", "acct_uk", at)
	mgPub(t, s, "pub_geo", "var_geo", "acct_uk", at)
	mgPub(t, s, "pub_ok", "var_ok", "acct_uk", at)
	cases := map[string]string{"pub_brand": "іншого бренду", "pub_lang": "uk-UA", "pub_geo": "GeoROI"}
	for id, part := range cases {
		v, err := s.PublicationGuard(ctx, id, now, false)
		if err != nil || v.Allow || v.Hold || !strings.Contains(v.Reason, part) {
			t.Fatalf("%s dry verdict %+v %v", id, v, err)
		}
		if st, _, _ := mgStatus(t, s, id); st != "SCHEDULED" {
			t.Fatalf("dry run moved %s to %s", id, st)
		}
	}
	if ev := mgEvents(t, s, "guard_reject"); len(ev) != 0 {
		t.Fatal("dry run wrote the journal", ev)
	}
	for id, part := range cases {
		v, err := s.PublicationGuard(ctx, id, now, true)
		st, code, reason := mgStatus(t, s, id)
		if err != nil || v.Allow || v.Hold || st != "ACTION_REQUIRED" || code != "NEEDS_HUMAN" || reason != v.Reason ||
			!strings.Contains(reason, part) {
			t.Fatalf("%s: %+v %v -> %s %s %s", id, v, err, st, code, reason)
		}
		// Asking again neither moves the row nor repeats the journal line.
		if v, err = s.PublicationGuard(ctx, id, now.Add(time.Minute), true); err != nil || v.Allow {
			t.Fatal(v, err)
		}
	}
	events := mgEvents(t, s, "guard_reject")
	refs := map[string]string{}
	for _, e := range events {
		refs[e.RefID] = e.ChannelID
	}
	if len(events) != 3 || refs["pub_brand"] != "acct_de" || refs["pub_lang"] != "acct_uk" || refs["pub_geo"] != "acct_uk" {
		t.Fatalf("one guard_reject per job on its channel: %+v", events)
	}
	if v, err := s.PublicationGuard(ctx, "pub_ok", now, true); err != nil || !v.Allow {
		t.Fatal("en and en-GB share the primary language", v, err)
	}
	if _, err := s.PublicationGuard(ctx, "pub_missing", now, true); err == nil {
		t.Fatal("unknown publication accepted")
	}
}

// A banned channel or a channel behind a burned or disabled proxy (its own key, or its phone's key
// when bound to a phone) waits: the row stays SCHEDULED and the hold is journaled once an hour.
func TestPublicationGuardHoldsBannedAndBurnedProxy(t *testing.T) {
	s, now := geoSetup(t)
	ctx := context.Background()
	at := FormatTime(now)
	hold := func(part string, step int) {
		t.Helper()
		v, err := s.PublicationGuard(ctx, "pub_uk", now.Add(time.Duration(step)*time.Minute), true)
		if err != nil || v.Allow || !v.Hold || !strings.Contains(v.Reason, part) {
			t.Fatalf("want hold %q: %+v %v", part, v, err)
		}
		if st, _, _ := mgStatus(t, s, "pub_uk"); st != "SCHEDULED" {
			t.Fatalf("hold moved the row to %s", st)
		}
	}
	execSeed(t, s, `UPDATE platform_accounts SET proxy_env_key='PROXY_UK_1' WHERE id='acct_uk'`)
	if err := s.SetProxyStatus(ctx, "PROXY_UK_1", ProxyBurned, "test", now); err != nil {
		t.Fatal(err)
	}
	hold("PROXY_UK_1 спалений", 0)
	hold("PROXY_UK_1 спалений", 1)
	if ev := mgEvents(t, s, "guard_hold"); len(ev) != 1 || ev[0].RefID != "pub_uk" || ev[0].ChannelID != "acct_uk" {
		t.Fatalf("one guard_hold per hour: %+v", ev)
	}
	if err := s.SetProxyStatus(ctx, "PROXY_UK_1", ProxyActive, "", now); err != nil {
		t.Fatal(err)
	}
	execSeed(t, s, `INSERT INTO android_devices(id,serial,proxy_env_key,created_at,updated_at) VALUES('dev_1','SER1','PROXY_UK_9',?1,?1)`, at)
	execSeed(t, s, `INSERT INTO account_device_bindings(account_id,device_id,app_package,created_at,updated_at)
 VALUES('acct_uk','dev_1','com.google.android.youtube',?1,?1)`, at)
	if err := s.SetProxyStatus(ctx, "PROXY_UK_9", ProxyDisabled, "", now); err != nil {
		t.Fatal(err)
	}
	hold("PROXY_UK_9 вимкнений", 2)
	execSeed(t, s, `DELETE FROM account_device_bindings WHERE account_id='acct_uk'`)
	if v, err := s.PublicationGuard(ctx, "pub_uk", now, true); err != nil || !v.Allow {
		t.Fatal("active proxy and live channel must pass", v, err)
	}
	if _, err := s.MarkChannelBanned(ctx, "acct_uk", "strike", now); err != nil {
		t.Fatal(err)
	}
	hold("Канал заблоковано", 3)
	hold("Канал заблоковано", 4)
	if ev := mgEvents(t, s, "guard_hold"); len(ev) != 3 {
		t.Fatalf("each distinct hold is journaled once: %+v", ev)
	}
	if v, err := s.PublicationGuard(ctx, "pub_uk", now, false); err != nil || !v.Hold {
		t.Fatal(v, err)
	}
}

// Graduating from the warmup that ban recovery started returns the channel to its base mission;
// a channel whose owner chose warmup as the base keeps it.
func TestWarmupGraduationEndsRecoveryOverlay(t *testing.T) {
	s, now := missionSetup(t)
	ctx := context.Background()
	if _, err := s.MarkChannelBanned(ctx, "acct_uk", "strike", now); err != nil {
		t.Fatal(err)
	}
	res, err := s.RecoverChannel(ctx, "acct_uk", BanRecovery{Action: "recover", NewProxyKey: "PROXY_UK_2", BurnOldProxy: true,
		ResetWarmup: true}, now)
	if err != nil || res.Passport.Mission.Mission != MissionWarmup || res.Passport.AccountStatus != "WARMING_UP" {
		t.Fatal(res, err)
	}
	later := now.Add(10 * 24 * time.Hour)
	if err := s.GraduateWarmupAccount(ctx, "acct_uk", later); err != nil {
		t.Fatal(err)
	}
	if m, _ := s.ChannelMission(ctx, "acct_uk"); m.Mission != MissionGrowth || m.Priority != 3 || m.Overlay != "" {
		t.Fatal("graduation must restore the base mission", m)
	}
	events, _ := s.ListChannelEvents(ctx, "acct_uk", 10)
	if len(events) == 0 || events[0].Kind != "mission" || !strings.Contains(events[0].Message, "Прогрів завершено") {
		t.Fatal(events)
	}
	if err := s.GraduateWarmupAccount(ctx, "acct_uk", later.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if again, _ := s.ListChannelEvents(ctx, "acct_uk", 10); len(again) != len(events) {
		t.Fatal("an already active channel changes nothing", again)
	}
	if _, err := s.SetChannelMission(ctx, "acct_uk", MissionInput{BaseMission: MissionWarmup}, later); err != nil {
		t.Fatal(err)
	}
	execSeed(t, s, `UPDATE platform_accounts SET account_status='WARMING_UP' WHERE id='acct_uk'`)
	if err := s.GraduateWarmupAccount(ctx, "acct_uk", later.Add(2*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if m, _ := s.ChannelMission(ctx, "acct_uk"); m.Mission != MissionWarmup || m.Priority != 4 {
		t.Fatal("the owner's warmup base stays", m)
	}
}

// GeoROI writes only frequency and format, and only on a channel whose mission it may tune. The
// snapshot check refuses a decision for a guarded channel; the SQL check skips it when the
// snapshot missed the guard, without failing the whole apply.
func TestGeoApplyRespectsMissionGuard(t *testing.T) {
	s, now := geoSetup(t)
	ctx := context.Background()
	if _, err := s.SetChannelMission(ctx, "acct_uk", MissionInput{BaseMission: MissionWarmup}, now); err != nil {
		t.Fatal(err)
	}
	passport := func() string {
		t.Helper()
		var out string
		if err := s.Reader().QueryRow(`SELECT proxy_env_key||'|'||coalesce(region_code,'')||'|'||brand_id||'|'||mission||'|'||
 base_mission||'|'||priority||'|'||max_posts_per_day||'|'||format_sec FROM platform_accounts WHERE id='acct_uk'`).Scan(&out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	before := passport()
	propose := func(forget bool) func(*AllocationPlan) {
		return func(p *AllocationPlan) {
			for i := range p.Channels {
				a := &p.Channels[i]
				if !a.Guarded {
					t.Fatalf("warmup channel must be guarded: %+v", a)
				}
				a.Guarded = !forget
				p.Decisions = append(p.Decisions, AllocationDecision{AccountID: a.AccountID, RegionCode: a.RegionCode,
					Platform: a.Platform, OldLimit: a.DailyLimit, NewLimit: a.DailyLimit, RecommendedLimit: a.DailyLimit,
					OldFormatSec: a.FormatSec, FormatSec: 110 - a.FormatSec, RecommendedFormatSec: 110 - a.FormatSec, Reason: "test"})
			}
		}
	}
	if _, err := s.PlanAllocation(ctx, now, "auto", AllocationApply, propose(false)); err == nil || !strings.Contains(err.Error(), "захист") {
		t.Fatal("a decision changing a guarded channel must be refused")
	}
	plan, err := s.PlanAllocation(ctx, now, "auto", AllocationApply, propose(true))
	if err != nil || len(plan.Decisions) != 1 {
		t.Fatal(plan, err)
	}
	d := plan.Decisions[0]
	if d.FormatSec != d.OldFormatSec || !d.OverriddenByManual || !strings.Contains(d.Reason, "Місія") {
		t.Fatalf("the SQL guard must skip the change: %+v", d)
	}
	if after := passport(); after != before {
		t.Fatalf("passport changed: %s -> %s", before, after)
	}
	var stored int
	if err := s.Reader().QueryRow(`SELECT format_sec FROM allocator_runs WHERE account_id='acct_uk'`).Scan(&stored); err != nil ||
		stored != d.OldFormatSec {
		t.Fatal("the ledger records the unchanged decision", stored, err)
	}
	// The same SQL predicate keeps a guarded channel out of implicit replication targets.
	err = s.WithWriteTx(ctx, func(c *sql.Conn) error {
		_, err := c.ExecContext(ctx, `UPDATE allocator_runs SET replication_slots=1, overridden_by_manual=0`)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if lanes, err := cloneLanes(ctx, s.Reader(), now); err != nil || len(lanes) != 0 {
		t.Fatal("guarded channel offered as a clone target", lanes, err)
	}
	if _, err := s.SetChannelMission(ctx, "acct_uk", MissionInput{BaseMission: MissionGrowth}, now); err != nil {
		t.Fatal(err)
	}
	if lanes, err := cloneLanes(ctx, s.Reader(), now); err != nil || len(lanes) != 1 {
		t.Fatal("a growth channel is a clone target again", lanes, err)
	}
}
