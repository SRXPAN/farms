package db

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"farms/internal/models"
)

func openMigratedTestStore(t *testing.T) (*Store, string) {
	t.Helper()
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "factory.db")
	store, err := Open(dbPath)
	if err != nil {
		t.Fatalf("Open(%s): %v", dbPath, err)
	}
	t.Cleanup(func() { _ = store.Close() })

	migDir := filepath.Join("..", "..", "migrations")
	ctx := context.Background()
	if err := store.MigrateDir(ctx, migDir); err != nil {
		t.Fatalf("MigrateDir: %v", err)
	}
	if err := store.MigrateDir(ctx, migDir); err != nil {
		t.Fatalf("second MigrateDir failed: %v", err)
	}
	return store, dir
}

func execSeed(t *testing.T, s *Store, query string, args ...any) {
	t.Helper()
	if _, err := s.Writer().ExecContext(context.Background(), query, args...); err != nil {
		t.Fatalf("seed query failed (%s): %v", query, err)
	}
}

func TestMigrationsReaderOnlyAndPartialIndexes(t *testing.T) {
	store, _ := openMigratedTestStore(t)
	ctx := context.Background()
	ts := FormatTime(time.Now())

	if _, err := store.Reader().ExecContext(ctx,
		"INSERT INTO brands(id,slug,name,niche,language,market_country,created_at,updated_at) VALUES('b1','b1','B1','tech','en-US','US',?,?)",
		ts, ts,
	); err == nil {
		t.Fatalf("expected reader pool write to fail under query_only=1")
	}

	execSeed(t, store,
		"INSERT INTO brands(id,slug,name,niche,language,market_country,created_at,updated_at) VALUES('brand_01','b1','Brand 1','tech','en-US','US',?,?)",
		ts, ts,
	)
	execSeed(t, store,
		"INSERT INTO platform_accounts(id,brand_id,platform,handle,execution_mode,account_status,created_at,updated_at) VALUES('acc_1','brand_01','tiktok','@one','manual_outbox','ACTIVE',?,?)",
		ts, ts,
	)
	// W4 (0012): multiple active accounts on the same brand+platform are now allowed.
	execSeed(t, store,
		"INSERT INTO platform_accounts(id,brand_id,platform,handle,execution_mode,account_status,created_at,updated_at) VALUES('acc_2','brand_01','tiktok','@two','manual_outbox','ACTIVE',?,?)",
		ts, ts,
	)
	// Duplicate (platform, handle) must still be blocked.
	if _, err := store.Writer().ExecContext(ctx,
		"INSERT INTO platform_accounts(id,brand_id,platform,handle,execution_mode,account_status,created_at,updated_at) VALUES('acc_3','brand_01','tiktok','@two','manual_outbox','ACTIVE',?,?)",
		ts, ts,
	); err == nil {
		t.Fatalf("expected unique constraint to block duplicate (platform, handle)")
	}

	execSeed(t, store,
		"INSERT INTO sources(id,url,origin_platform,external_id,status,created_at,updated_at) VALUES('src_1','https://yt/1','youtube','ext1','CLIPPED',?,?)",
		ts, ts,
	)
	execSeed(t, store,
		"INSERT INTO source_clips(id,source_id,start_ms,end_ms,recipe_id,status,created_at,updated_at) VALUES('clip_1','src_1',1000,31000,'long_talking_basic','READY',?,?)",
		ts, ts,
	)
	execSeed(t, store,
		"INSERT INTO variants(id,clip_id,brand_id,recipe_id,language,status,created_at,updated_at) VALUES('var_1','clip_1','brand_01','long_talking_basic','en-US','READY',?,?)",
		ts, ts,
	)
	execSeed(t, store,
		"INSERT INTO publications(id,variant_id,account_id,platform,scheduled_at,status,created_at,updated_at) VALUES('pub_1','var_1','acc_1','tiktok',?,'PUBLISHED',?,?)",
		ts, ts, ts,
	)
	// W4 (0012): duplicate active (variant_id, account_id) is blocked, while a second account on the same platform succeeds.
	if _, err := store.Writer().ExecContext(ctx,
		"INSERT INTO publications(id,variant_id,account_id,platform,scheduled_at,status,created_at,updated_at) VALUES('pub_dup','var_1','acc_1','tiktok',?,'SCHEDULED',?,?)",
		ts, ts, ts,
	); err == nil {
		t.Fatalf("expected partial unique index to block second non-superseded publication for same account")
	}
	execSeed(t, store,
		"INSERT INTO publications(id,variant_id,account_id,platform,scheduled_at,status,created_at,updated_at) VALUES('pub_2','var_1','acc_2','tiktok',?,'SCHEDULED',?,?)",
		ts, ts, ts,
	)

	if err := store.AdvanceStatus(ctx, TablePublications, "pub_1", "PUBLISHED", "SUPERSEDED", time.Now()); err != nil {
		t.Fatalf("AdvanceStatus to SUPERSEDED: %v", err)
	}
	execSeed(t, store,
		"INSERT INTO publications(id,variant_id,account_id,platform,scheduled_at,status,created_at,updated_at) VALUES('pub_3','var_1','acc_1','tiktok',?,'SCHEDULED',?,?)",
		ts, ts, ts,
	)
}

func TestConcurrentClaimNoBusy(t *testing.T) {
	store, _ := openMigratedTestStore(t)
	ctx := context.Background()
	ts := FormatTime(time.Now())

	execSeed(t, store,
		"INSERT INTO sources(id,url,origin_platform,external_id,status,created_at,updated_at) VALUES('src_race','https://yt/r','youtube','r1','PENDING',?,?)",
		ts, ts,
	)

	const workers = 10
	var wins atomic.Int32
	var wg sync.WaitGroup
	wg.Add(workers)
	for i := 0; i < workers; i++ {
		go func(idx int) {
			defer wg.Done()
			claimed, err := store.ClaimJob(
				ctx, TableSources, "src_race",
				string(models.SourcePending), string(models.SourceDownloading), "boot-race", time.Now(),
			)
			if err != nil {
				t.Errorf("worker %d ClaimJob error: %v", idx, err)
				return
			}
			if claimed {
				wins.Add(1)
			}
		}(i)
	}
	wg.Wait()

	if got := wins.Load(); got != 1 {
		t.Fatalf("expected exactly 1 CAS winner, got %d", got)
	}
}

func TestRecordFailureCheckpointsQuarantineAndCommitPoint(t *testing.T) {
	store, _ := openMigratedTestStore(t)
	ctx := context.Background()
	t0 := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	ts := FormatTime(t0)

	execSeed(t, store, "INSERT INTO brands(id,slug,name,niche,language,market_country,created_at,updated_at) VALUES('b1','b1','B1','tech','en-US','US',?,?)", ts, ts)
	execSeed(t, store, "INSERT INTO brands(id,slug,name,niche,language,market_country,created_at,updated_at) VALUES('b2','b2','B2','tech','en-US','US',?,?)", ts, ts)
	execSeed(t, store, "INSERT INTO platform_accounts(id,brand_id,platform,handle,execution_mode,account_status,created_at,updated_at) VALUES('a1','b1','youtube','@b1','manual_outbox','ACTIVE',?,?)", ts, ts)
	execSeed(t, store, "INSERT INTO sources(id,url,origin_platform,external_id,status,created_at,updated_at) VALUES('s1','https://yt/1','youtube','1','CLIPPED',?,?)", ts, ts)
	execSeed(t, store, "INSERT INTO source_clips(id,source_id,start_ms,end_ms,recipe_id,status,created_at,updated_at) VALUES('c1','s1',0,20000,'long_talking_basic','READY',?,?)", ts, ts)
	execSeed(t, store, "INSERT INTO source_clips(id,source_id,start_ms,end_ms,recipe_id,status,created_at,updated_at) VALUES('c2','s1',25000,45000,'long_talking_basic','READY',?,?)", ts, ts)
	execSeed(t, store, "INSERT INTO variants(id,clip_id,brand_id,recipe_id,language,status,created_at,updated_at) VALUES('v1','c1','b1','long_talking_basic','en-US','MUTATED',?,?)", ts, ts)
	execSeed(t, store, "INSERT INTO variants(id,clip_id,brand_id,recipe_id,language,status,created_at,updated_at) VALUES('v2','c2','b1','long_talking_basic','en-US','PENDING',?,?)", ts, ts)
	execSeed(t, store, "INSERT INTO variants(id,clip_id,brand_id,recipe_id,language,status,created_at,updated_at) VALUES('v3','c1','b2','long_talking_basic','en-US','READY',?,?)", ts, ts)
	execSeed(t, store, "INSERT INTO publications(id,variant_id,account_id,platform,scheduled_at,status,created_at,updated_at) VALUES('p1','v3','a1','youtube',?,'SCHEDULED',?,?)", ts, ts, ts)

	for attempt := 1; attempt <= 3; attempt++ {
		now := t0.Add(time.Duration(attempt) * 10 * time.Minute)
		claimed, err := store.ClaimJob(ctx, TableVariants, "v1", "MUTATED", "RENDERING", "boot-1", now)
		if err != nil || !claimed {
			t.Fatalf("attempt %d ClaimJob: claimed=%v err=%v", attempt, claimed, err)
		}
		nextSt, err := store.RecordFailure(ctx, TableVariants, "v1", "RENDERING", models.CoreErrTimeout, "ffmpeg timeout", now)
		if err != nil {
			t.Fatalf("attempt %d RecordFailure: %v", attempt, err)
		}
		if attempt < 3 {
			if nextSt != "MUTATED" {
				t.Fatalf("attempt %d nextSt=%s, want MUTATED", attempt, nextSt)
			}
			early, err := store.ClaimJob(ctx, TableVariants, "v1", "MUTATED", "RENDERING", "boot-1", now.Add(5*time.Second))
			if err != nil || early {
				t.Fatalf("expected next_retry_at gating to block early claim: early=%v err=%v", early, err)
			}
		} else if nextSt != "QUARANTINE" {
			t.Fatalf("attempt 3 nextSt=%s, want QUARANTINE", nextSt)
		}
	}

	if ok, err := store.ClaimJob(ctx, TableVariants, "v2", "PENDING", "MUTATING", "boot-1", t0); err != nil || !ok {
		t.Fatalf("ClaimJob v2: %v %v", ok, err)
	}
	st, err := store.RecordFailure(ctx, TableVariants, "v2", "MUTATING", models.CoreErrContentRejected, "wrong language", t0)
	if err != nil || st != "FAILED" {
		t.Fatalf("expected FAILED on CONTENT_REJECTED, got %s err=%v", st, err)
	}

	if ok, err := store.ClaimJob(ctx, TablePublications, "p1", "SCHEDULED", "PUBLISHING", "boot-1", t0); err != nil || !ok {
		t.Fatalf("ClaimJob p1: %v %v", ok, err)
	}
	if err := store.MarkPublicationCommitPoint(ctx, "p1", t0); err != nil {
		t.Fatalf("MarkPublicationCommitPoint: %v", err)
	}
	pubSt, err := store.RecordFailure(ctx, TablePublications, "p1", "PUBLISHING", models.CoreErrTimeout, "redirect timeout", t0)
	if err != nil || pubSt != "NEEDS_HUMAN" {
		t.Fatalf("expected NEEDS_HUMAN after commit_point, got %s err=%v", pubSt, err)
	}
	var errCode string
	if err := store.Reader().QueryRowContext(ctx, "SELECT error_code FROM publications WHERE id='p1'").Scan(&errCode); err != nil || errCode != string(models.CoreErrVerifyIfPublished) {
		t.Fatalf("expected VERIFY_IF_PUBLISHED, got %q err=%v", errCode, err)
	}
}

func TestRecoverStuckJobsAndPartCleanup(t *testing.T) {
	store, root := openMigratedTestStore(t)
	ctx := context.Background()
	now := time.Date(2026, 12, 8, 15, 0, 0, 0, time.UTC)
	tsNow := FormatTime(now)
	tsOld := FormatTime(now.Add(-45 * time.Minute))
	tsFresh := FormatTime(now.Add(-5 * time.Minute))

	execSeed(t, store, "INSERT INTO brands(id,slug,name,niche,language,market_country,created_at,updated_at) VALUES('b1','b1','B1','tech','en-US','US',?,?)", tsNow, tsNow)
	execSeed(t, store, "INSERT INTO platform_accounts(id,brand_id,platform,handle,execution_mode,account_status,created_at,updated_at) VALUES('a1','b1','youtube','@b1','manual_outbox','ACTIVE',?,?)", tsNow, tsNow)
	execSeed(t, store, "INSERT INTO sources(id,url,origin_platform,external_id,status,worker_boot_id,locked_at,created_at,updated_at) VALUES('s_old','https://yt/1','youtube','1','DOWNLOADING','old-boot',?,?,?)", tsFresh, tsNow, tsNow)
	execSeed(t, store, "INSERT INTO sources(id,url,origin_platform,external_id,status,worker_boot_id,locked_at,created_at,updated_at) VALUES('s_stale','https://yt/2','youtube','2','TRANSCRIBING','cur-boot',?,?,?)", tsOld, tsNow, tsNow)
	execSeed(t, store, "INSERT INTO sources(id,url,origin_platform,external_id,status,worker_boot_id,locked_at,created_at,updated_at) VALUES('s_fresh','https://yt/3','youtube','3','DOWNLOADING','cur-boot',?,?,?)", tsFresh, tsNow, tsNow)
	execSeed(t, store, "INSERT INTO source_clips(id,source_id,start_ms,end_ms,recipe_id,status,created_at,updated_at) VALUES('c1','s_old',0,15000,'long_talking_basic','READY',?,?)", tsNow, tsNow)
	execSeed(t, store, "INSERT INTO variants(id,clip_id,brand_id,recipe_id,language,status,worker_boot_id,locked_at,created_at,updated_at) VALUES('v_render','c1','b1','long_talking_basic','en-US','RENDERING','old-boot',?,?,?)", tsFresh, tsNow, tsNow)
	execSeed(t, store, "INSERT INTO publications(id,variant_id,account_id,platform,commit_point_reached,scheduled_at,status,worker_boot_id,locked_at,created_at,updated_at) VALUES('p_commit','v_render','a1','youtube',1,?,'PUBLISHING','old-boot',?,?,?)", tsNow, tsFresh, tsNow, tsNow)

	tempDir := filepath.Join(root, "temp", "s_old")
	if err := os.MkdirAll(tempDir, 0o755); err != nil {
		t.Fatal(err)
	}
	partFile := filepath.Join(tempDir, "video.mp4.part")
	keepFile := filepath.Join(tempDir, "video.mp4")
	if err := os.WriteFile(partFile, []byte("partial"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(keepFile, []byte("valid"), 0o644); err != nil {
		t.Fatal(err)
	}

	report, err := store.RecoverStuckJobs(ctx, "cur-boot", now, 30*time.Minute, filepath.Join(root, "temp"))
	if err != nil {
		t.Fatalf("RecoverStuckJobs: %v", err)
	}
	if report.RecoveredJobs != 4 || report.VerifiedHumanPubs != 1 || report.RemovedPartFiles != 1 {
		t.Fatalf("unexpected recovery report: %+v", report)
	}

	assertStatus := func(table, id, want string) {
		t.Helper()
		var got string
		if err := store.Reader().QueryRowContext(ctx, "SELECT status FROM "+table+" WHERE id=?", id).Scan(&got); err != nil {
			t.Fatalf("query %s/%s: %v", table, id, err)
		}
		if got != want {
			t.Errorf("%s/%s status=%s, want %s", table, id, got, want)
		}
	}
	assertStatus("sources", "s_old", "PENDING")
	assertStatus("sources", "s_stale", "TRIAGED")
	assertStatus("sources", "s_fresh", "DOWNLOADING")
	assertStatus("variants", "v_render", "MUTATED")
	assertStatus("publications", "p_commit", "NEEDS_HUMAN")

	if _, err := os.Stat(partFile); !os.IsNotExist(err) {
		t.Errorf("expected .part file to be removed")
	}
	if _, err := os.Stat(keepFile); err != nil {
		t.Errorf("expected .mp4 file to be kept: %v", err)
	}
}

func TestAcquireDaemonLock(t *testing.T) {
	store, root := openMigratedTestStore(t)
	lockPath := filepath.Join(root, "data", "factory.lock")

	lock1, err := AcquireDaemonLock(lockPath)
	if err != nil {
		t.Fatalf("first AcquireDaemonLock: %v", err)
	}
	defer func() { _ = lock1.Release() }()

	if _, err := AcquireDaemonLock(lockPath); !errors.Is(err, ErrDaemonAlreadyRunning) {
		t.Fatalf("expected ErrDaemonAlreadyRunning on second lock, got %v", err)
	}

	// Short CLI write transactions must still work while the daemon lock is held.
	ts := FormatTime(time.Now())
	execSeed(t, store, "INSERT INTO brands(id,slug,name,niche,language,market_country,created_at,updated_at) VALUES('b_cli','b_cli','CLI','tech','en-US','US',?,?)", ts, ts)

	if err := lock1.Release(); err != nil {
		t.Fatalf("Release: %v", err)
	}
	lock2, err := AcquireDaemonLock(lockPath)
	if err != nil {
		t.Fatalf("re-acquire after Release: %v", err)
	}
	_ = lock2.Release()
}
