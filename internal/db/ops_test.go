package db

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRegistryBrandAndAccountLifecycle(t *testing.T) {
	store, _ := openMigratedTestStore(t)
	ctx := context.Background()
	now := time.Date(2026, 12, 8, 13, 0, 0, 0, time.UTC)

	if _, err := store.CreateBrand(ctx, Brand{
		Slug: "bad", Name: "Bad", Niche: "tech", Language: "en-US", MarketCountry: "US", TargetTimezone: "Mars/Olympus",
	}, now); err == nil {
		t.Fatalf("expected invalid timezone to be rejected")
	}

	b, err := store.CreateBrand(ctx, Brand{
		Slug: "tech_en", Name: "Tech EN", Niche: "tech", Language: "en-US", MarketCountry: "US", TargetTimezone: "America/New_York",
	}, now)
	if err != nil {
		t.Fatalf("CreateBrand: %v", err)
	}
	if b.ID != "brand_tech_en" {
		t.Errorf("auto ID = %q, want brand_tech_en", b.ID)
	}
	if err := store.SetBrandStatus(ctx, "tech_en", "PAUSED", now); err != nil {
		t.Fatalf("SetBrandStatus: %v", err)
	}
	brands, err := store.ListBrands(ctx)
	if err != nil || len(brands) != 1 || brands[0].Status != "PAUSED" {
		t.Fatalf("unexpected ListBrands: %+v err=%v", brands, err)
	}

	acc1, err := store.CreateAccount(ctx, PlatformAccount{
		ID: "acc_yt_1", BrandID: b.ID, Platform: "youtube", Handle: "@tech_yt", ExecutionMode: "manual_outbox",
	}, now)
	if err != nil {
		t.Fatalf("CreateAccount: %v", err)
	}
	if acc1.AccountStatus != "ACTIVE" {
		t.Errorf("manual_outbox account should default ACTIVE, got %s", acc1.AccountStatus)
	}

	if st, _, err := store.SetAccountAction(ctx, acc1.ID, "pause", now); err != nil || st != "COOLDOWN" {
		t.Fatalf("pause: st=%s err=%v", st, err)
	}
	if st, _, err := store.SetAccountAction(ctx, acc1.ID, "resume", now); err != nil || st != "ACTIVE" {
		t.Fatalf("resume: st=%s err=%v", st, err)
	}

	// Seed a SCHEDULED publication on acc_yt_1, ban acc_yt_1, then add replacement account.
	ts := FormatTime(now)
	execSeed(t, store, "INSERT INTO sources(id,url,origin_platform,external_id,status,created_at,updated_at) VALUES('s1','https://yt/1','youtube','1','CLIPPED',?,?)", ts, ts)
	execSeed(t, store, "INSERT INTO source_clips(id,source_id,start_ms,end_ms,recipe_id,status,created_at,updated_at) VALUES('c1','s1',0,15000,'long_talking_basic','READY',?,?)", ts, ts)
	execSeed(t, store, "INSERT INTO variants(id,clip_id,brand_id,recipe_id,language,status,created_at,updated_at) VALUES('v1','c1',?,'long_talking_basic','en-US','READY',?,?)", b.ID, ts, ts)
	execSeed(t, store, "INSERT INTO publications(id,variant_id,account_id,platform,scheduled_at,status,created_at,updated_at) VALUES('p1','v1',?,'youtube',?,'SCHEDULED',?,?)", acc1.ID, ts, ts, ts)

	if st, _, err := store.SetAccountAction(ctx, acc1.ID, "ban", now); err != nil || st != "BANNED" {
		t.Fatalf("ban: st=%s err=%v", st, err)
	}
	if _, _, err := store.SetAccountAction(ctx, acc1.ID, "resume", now); err == nil {
		t.Fatalf("resuming a BANNED account must fail")
	}

	acc2, err := store.CreateAccount(ctx, PlatformAccount{
		ID: "acc_yt_2", BrandID: b.ID, Platform: "youtube", Handle: "@tech_yt_bak", ExecutionMode: "manual_outbox",
	}, now.Add(time.Second))
	if err != nil {
		t.Fatalf("CreateAccount replacement: %v", err)
	}

	var reboundAcc string
	if err := store.Reader().QueryRowContext(ctx, "SELECT account_id FROM publications WHERE id='p1'").Scan(&reboundAcc); err != nil {
		t.Fatal(err)
	}
	if reboundAcc != acc2.ID {
		t.Fatalf("expected p1 rebound to %s, got %s", acc2.ID, reboundAcc)
	}
}

func TestManualRetryAndStatusReport(t *testing.T) {
	store, root := openMigratedTestStore(t)
	ctx := context.Background()
	now := time.Date(2026, 12, 8, 14, 0, 0, 0, time.UTC)
	ts := FormatTime(now)

	videoFile := filepath.Join(root, "var1.mp4")
	if err := os.WriteFile(videoFile, []byte("rendered-video"), 0o644); err != nil {
		t.Fatal(err)
	}

	execSeed(t, store, "INSERT INTO brands(id,slug,name,niche,language,market_country,created_at,updated_at) VALUES('b1','b1','B1','tech','en-US','US',?,?)", ts, ts)
	execSeed(t, store, "INSERT INTO platform_accounts(id,brand_id,platform,handle,execution_mode,account_status,created_at,updated_at) VALUES('a1','b1','youtube','@b1','manual_outbox','ACTIVE',?,?)", ts, ts)
	execSeed(t, store, "INSERT INTO sources(id,url,origin_platform,external_id,status,created_at,updated_at) VALUES('s1','https://yt/1','youtube','1','CLIPPED',?,?)", ts, ts)
	execSeed(t, store, "INSERT INTO source_clips(id,source_id,start_ms,end_ms,recipe_id,status,created_at,updated_at) VALUES('c1','s1',0,15000,'long_talking_basic','READY',?,?)", ts, ts)
	execSeed(t, store, "INSERT INTO source_clips(id,source_id,start_ms,end_ms,recipe_id,status,created_at,updated_at) VALUES('c2','s1',20000,35000,'long_talking_basic','READY',?,?)", ts, ts)
	execSeed(t, store, "INSERT INTO source_clips(id,source_id,start_ms,end_ms,recipe_id,status,created_at,updated_at) VALUES('c3','s1',40000,55000,'long_talking_basic','READY',?,?)", ts, ts)
	execSeed(t, store, "INSERT INTO variants(id,clip_id,brand_id,recipe_id,language,script_json,video_path,status,retry_count,error_code,created_at,updated_at) VALUES('v_render','c1','b1','long_talking_basic','en-US','{\"hook\":\"hi\"}',?,'QUARANTINE',3,'TIMEOUT',?,?)", videoFile, ts, ts)
	execSeed(t, store, "INSERT INTO variants(id,clip_id,brand_id,recipe_id,language,script_json,video_path,status,retry_count,error_code,created_at,updated_at) VALUES('v_mut','c2','b1','long_talking_basic','en-US','{\"hook\":\"hi\"}','','FAILED',1,'CONTENT_REJECTED',?,?)", ts, ts)
	execSeed(t, store, "INSERT INTO variants(id,clip_id,brand_id,recipe_id,language,script_json,video_path,status,retry_count,error_code,created_at,updated_at) VALUES('v_empty','c3','b1','long_talking_basic','en-US','{}','','FAILED',1,'TRANSIENT_ERROR',?,?)", ts, ts)
	execSeed(t, store, "INSERT INTO publications(id,variant_id,account_id,platform,commit_point_reached,scheduled_at,status,error_code,created_at,updated_at) VALUES('p1','v_render','a1','youtube',1,?,'NEEDS_HUMAN','VERIFY_IF_PUBLISHED',?,?)", ts, ts, ts)

	lockPath := filepath.Join(root, "data", "factory.lock")
	lock, err := AcquireDaemonLock(lockPath)
	if err != nil {
		t.Fatal(err)
	}
	rep, err := store.GetStatusReport(ctx, lockPath)
	if err != nil {
		t.Fatal(err)
	}
	if !rep.DaemonRunning || len(rep.Problems) != 4 || rep.Counts["variants"]["QUARANTINE"] != 1 {
		t.Fatalf("unexpected status report: %+v", rep)
	}
	_ = lock.Release()

	if st, err := store.ManualRetry(ctx, "variant", "v_render", false, now); err != nil || st != "RENDERED" {
		t.Fatalf("expected v_render -> RENDERED, got %s err=%v", st, err)
	}
	if st, err := store.ManualRetry(ctx, "variant", "v_mut", false, now); err != nil || st != "MUTATED" {
		t.Fatalf("expected v_mut -> MUTATED, got %s err=%v", st, err)
	}
	if st, err := store.ManualRetry(ctx, "variant", "v_empty", false, now); err != nil || st != "PENDING" {
		t.Fatalf("expected v_empty -> PENDING, got %s err=%v", st, err)
	}

	if _, err := store.ManualRetry(ctx, "publication", "p1", false, now); err == nil || !strings.Contains(err.Error(), "force-reupload") {
		t.Fatalf("expected commit_point=1 retry to require --force-reupload, got %v", err)
	}
	if st, err := store.ManualRetry(ctx, "publication", "p1", true, now); err != nil || st != "SCHEDULED" {
		t.Fatalf("expected p1 -> SCHEDULED with --force-reupload, got %s err=%v", st, err)
	}
}
