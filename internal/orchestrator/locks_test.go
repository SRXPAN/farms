package orchestrator

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

func TestExclusivePoolsRejectCombinations(t *testing.T) {
	pools := NewPools(1, 2, 2)
	ctx := context.Background()

	if _, err := pools.AcquireOrdered(ctx, GPULock(), BrowserLock()); !errors.Is(err, ErrInvalidLockCombination) {
		t.Fatalf("expected ErrInvalidLockCombination for GPU+Browser, got %v", err)
	}
	if _, err := pools.AcquireOrdered(ctx, CPURenderLock(), ProxyLock("p1")); !errors.Is(err, ErrInvalidLockCombination) {
		t.Fatalf("expected ErrInvalidLockCombination for CPURender+Proxy, got %v", err)
	}
	if _, err := pools.AcquireOrdered(ctx, GPULock(), CPURenderLock()); !errors.Is(err, ErrInvalidLockCombination) {
		t.Fatalf("expected ErrInvalidLockCombination for GPU+CPURender, got %v", err)
	}
	if _, err := pools.AcquireOrdered(ctx, ProxyLock("")); !errors.Is(err, ErrInvalidLockCombination) {
		t.Fatalf("expected ErrInvalidLockCombination for empty proxy ID, got %v", err)
	}
}

func TestProcessGPUSerializesSeparateProductionPools(t *testing.T) {
	a, b := NewPools(1, 2, 2), NewPools(0, 0, 0)
	release, err := a.AcquireOrdered(context.Background(), GPULock())
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	if unexpected, err := b.AcquireOrdered(ctx, GPULock()); !errors.Is(err, context.DeadlineExceeded) {
		if unexpected != nil {
			unexpected()
		}
		t.Fatal("second GPU consumer ran concurrently", err)
	}
	release()
	if GPUInUse() {
		t.Fatal("GPU leaked")
	}
	free, err := b.AcquireOrdered(context.Background(), GPULock())
	if err != nil {
		t.Fatal(err)
	}
	free()
}

func TestCanceledReservationsAreReclaimed(t *testing.T) {
	p := NewPools(1, 2, 2)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	for range 200 {
		if release, err := p.AcquireOrdered(ctx, ADBDeviceLock("d"), ProxyLock("proxy")); release != nil || !errors.Is(err, context.Canceled) {
			t.Fatalf("canceled job got a slot: %v", err)
		}
	}
	if len(p.keyed) != 0 {
		t.Fatal("canceled reservations retained", len(p.keyed))
	}
}

func TestAcquireOrderedNoDeadlockUnderContention(t *testing.T) {
	pools := NewPools(1, 2, 2)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			// Pass keys deliberately out of order (Proxy -> ADB -> Browser).
			rel, err := pools.AcquireOrdered(
				ctx,
				ProxyLock("p1"),
				ADBDeviceLock("dev1"),
				BrowserLock(),
				BrowserLock(), // duplicate should be deduped safely
			)
			if err != nil {
				t.Errorf("goroutine %d AcquireOrdered failed: %v", idx, err)
				return
			}
			time.Sleep(2 * time.Millisecond)
			rel()
			rel() // idempotent release
		}(i)
	}
	wg.Wait()
	if len(pools.keyed) != 0 {
		t.Fatal("leaked dynamic locks", len(pools.keyed))
	}
}

func TestAcquireOrderedTimeoutRollsBackPartialLocks(t *testing.T) {
	pools := NewPools(1, 2, 2)

	// Hold ProxyLock("p1") so the next caller acquires Browser+ADB and times out on Proxy.
	holdRel, err := pools.AcquireOrdered(context.Background(), ProxyLock("p1"))
	if err != nil {
		t.Fatal(err)
	}
	defer holdRel()

	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Millisecond)
	defer cancel()

	if _, err := pools.AcquireOrdered(ctx, ProxyLock("p1"), ADBDeviceLock("dev1"), BrowserLock()); !errors.Is(err, ErrLockWaitTimeout) {
		t.Fatalf("expected ErrLockWaitTimeout, got %v", err)
	}

	// Verify BrowserLock and ADBDeviceLock were rolled back immediately.
	quickCtx, quickCancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer quickCancel()
	rel, err := pools.AcquireOrdered(quickCtx, BrowserLock(), ADBDeviceLock("dev1"))
	if err != nil {
		t.Fatalf("expected Browser and ADB locks to be freed after rollback: %v", err)
	}
	rel()
}
