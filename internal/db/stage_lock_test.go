package db_test

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"farms/internal/db"
	"farms/migrations"
)

func TestLeaseConcurrentReleaseAndReacquire(t *testing.T) {
	s, path := openStageLeaseTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	l, err := s.AcquireStageLease(ctx, path, db.StageProduce, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for range 12 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := l.Release(); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	next, err := s.AcquireStageLease(ctx, path, db.StageProduce, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if err = next.Release(); err != nil {
		t.Fatal(err)
	}
}

func TestStageLeaseReleaseErrorRetained(t *testing.T) {
	s, path := openStageLeaseTestStore(t)
	l, err := s.AcquireStageLease(context.Background(), path, db.StageProduce, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
	first, second := l.Release(), l.Release()
	if first == nil || second != first {
		t.Fatal("release lost first error", first, second)
	}
}

func openStageLeaseTestStore(t *testing.T) (*db.Store, string) {
	t.Helper()
	root := t.TempDir()
	store, err := db.Open(filepath.Join(root, "factory.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	if err := store.MigrateFS(context.Background(), migrations.FS); err != nil {
		t.Fatal(err)
	}
	return store, filepath.Join(root, "data", "factory.lock")
}

func TestStageLeaseConcurrentConflictAndList(t *testing.T) {
	ctx := context.Background()
	store, lockPath := openStageLeaseTestStore(t)

	idle, err := store.ListStageLeases(ctx, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	if len(idle) != 3 ||
		idle[0].Stage != db.StageCollect || idle[1].Stage != db.StageProduce || idle[2].Stage != db.StagePublish ||
		idle[0].Active || idle[1].Active || idle[2].Active {
		t.Fatalf("unexpected initial ListStageLeases: %+v", idle)
	}

	lCollect, err := store.AcquireStageLease(ctx, lockPath, db.StageCollect, time.Minute)
	if err != nil {
		t.Fatalf("acquire collect: %v", err)
	}
	defer func() { _ = lCollect.Release() }()

	lProduce, err := store.AcquireStageLease(ctx, lockPath, db.StageProduce, time.Minute)
	if err != nil {
		t.Fatalf("acquire produce: %v", err)
	}
	defer func() { _ = lProduce.Release() }()

	lPublish, err := store.AcquireStageLease(ctx, lockPath, db.StagePublish, time.Minute)
	if err != nil {
		t.Fatalf("acquire publish: %v", err)
	}
	defer func() { _ = lPublish.Release() }()

	if _, err := store.AcquireStageLease(ctx, lockPath, db.StageCollect, time.Minute); !errors.Is(err, db.ErrDaemonAlreadyRunning) {
		t.Fatalf("expected ErrDaemonAlreadyRunning for duplicate active stage, got %v", err)
	}

	now := time.Now().UTC()
	active, err := store.ListStageLeases(ctx, now)
	if err != nil {
		t.Fatal(err)
	}
	if len(active) != 3 {
		t.Fatalf("expected 3 stage entries, got %d", len(active))
	}
	for i, stage := range []string{db.StageCollect, db.StageProduce, db.StagePublish} {
		if active[i].Stage != stage || !active[i].Active || active[i].OwnerID == "" || active[i].ExpiresAt == "" {
			t.Fatalf("unexpected active lease[%d]: %+v", i, active[i])
		}
	}

	if err := lProduce.Release(); err != nil {
		t.Fatalf("release produce: %v", err)
	}
	partial, err := store.ListStageLeases(ctx, now)
	if err != nil {
		t.Fatal(err)
	}
	if !partial[0].Active || partial[1].Active || partial[1].OwnerID != "" || !partial[2].Active {
		t.Fatalf("unexpected leases after releasing produce: %+v", partial)
	}
}

func TestStageLeaseRecoveryAndStartup(t *testing.T) {
	ctx := context.Background()
	store, _ := openStageLeaseTestStore(t)
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)

	seedLease := func(stage, owner string, exp time.Time) {
		t.Helper()
		ts := db.FormatTime(now.Add(-5 * time.Minute))
		err := store.WithWriteTx(ctx, func(c *sql.Conn) error {
			_, err := c.ExecContext(ctx,
				`INSERT INTO stage_leases(stage, owner_id, acquired_at, heartbeat_at, expires_at) VALUES(?, ?, ?, ?, ?)`,
				stage, owner, ts, ts, db.FormatTime(exp))
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}

	seedLease(db.StageCollect, "dead-collect", now.Add(-time.Minute))
	seedLease(db.StageProduce, "live-produce", now.Add(5*time.Minute))

	before, err := store.ListStageLeases(ctx, now)
	if err != nil {
		t.Fatal(err)
	}
	if before[0].Active || before[0].OwnerID != "dead-collect" || !before[1].Active || before[2].Active || before[2].OwnerID != "" {
		t.Fatalf("unexpected pre-recovery leases: %+v", before)
	}

	removed, err := store.RecoverExpiredStageLeases(ctx, now)
	if err != nil || removed != 1 {
		t.Fatalf("RecoverExpiredStageLeases removed=%d err=%v", removed, err)
	}

	after, err := store.ListStageLeases(ctx, now)
	if err != nil {
		t.Fatal(err)
	}
	if after[0].OwnerID != "" || !after[1].Active || after[1].OwnerID != "live-produce" || after[2].OwnerID != "" {
		t.Fatalf("unexpected post-recovery leases: %+v", after)
	}

	seedLease(db.StagePublish, "dead-publish-boundary", now)
	rep, err := store.RecoverStartup(ctx, "boot-m4", now)
	if err != nil || rep.ExpiredLeases != 1 {
		t.Fatalf("RecoverStartup rep=%+v err=%v", rep, err)
	}

	final, err := store.ListStageLeases(ctx, now)
	if err != nil {
		t.Fatal(err)
	}
	if final[0].OwnerID != "" || !final[1].Active || final[1].OwnerID != "live-produce" || final[2].OwnerID != "" {
		t.Fatalf("unexpected post-startup leases: %+v", final)
	}
}
