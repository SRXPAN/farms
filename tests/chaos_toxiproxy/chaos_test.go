package chaos_toxiproxy_test

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"farms/internal/db"
	"farms/internal/publisher"
	"farms/internal/tracker"
	"farms/tests/chaos_toxiproxy"
)

const (
	latency = chaos_toxiproxy.ToxicLatency
	reset   = chaos_toxiproxy.ToxicResetBeforeUpstream
	drop    = chaos_toxiproxy.ToxicDropResponseAfterAccept
)

func TestOnlyLoopbackIsReachable(t *testing.T) {
	if _, err := chaos_toxiproxy.NewFaultProxy("https://example.com"); err == nil {
		t.Fatal("expected FaultProxy to reject non-loopback upstream")
	}
	newWorld(t)
	if res, err := http.Get("https://example.com/"); err == nil {
		res.Body.Close()
		t.Fatal("the test transport let a real host through")
	}
}

// Every request of the Meta cycle fails once in every way. The post appears at most once, and the
// slot always ends as published or waits for the owner.
func TestMetaCycleUnderFaults(t *testing.T) {
	for _, c := range []struct {
		step, path string
		kind       chaos_toxiproxy.ToxicKind
		want       string
		submits    int
	}{
		{"create", createPath, latency, "PUBLISHED", 1},
		{"create", createPath, reset, "PUBLISHED", 1},
		{"create", createPath, drop, "PUBLISHED", 1}, // an orphan container is never submitted
		{"status", statusPath, latency, "PUBLISHED", 1},
		{"status", statusPath, reset, "PUBLISHED", 1},
		{"status", statusPath, drop, "PUBLISHED", 1},
		{"submit", submitPath, latency, "PUBLISHED", 1},
		{"submit", submitPath, reset, "ACTION_REQUIRED", 0}, // the client cannot tell it from a lost reply
		{"submit", submitPath, drop, "ACTION_REQUIRED", 1},
	} {
		t.Run(c.step+"_"+string(c.kind), func(t *testing.T) {
			w := newWorld(t)
			ctx, id := context.Background(), w.slot()
			w.proxy.SetToxic(chaos_toxiproxy.Toxic{Kind: c.kind, Delay: 50 * time.Millisecond, MatchPath: c.path, Remaining: 1})
			for range 4 {
				_, _ = w.tick(ctx)
			}
			s := w.proxy.Stats()
			if s.LatencyInjected+s.ResetBeforeUpstream+s.DroppedAfterAccept != 1 {
				t.Fatalf("the fault did not fire: %+v", s)
			}
			// A restart must not repeat anything either.
			_, err := w.store.RecoverStartup(ctx, "boot-2", time.Now().Add(time.Hour))
			w.check(err)
			_, _ = w.tick(ctx)
			state, commit := w.status(id)
			if state != c.want || w.up.submits() != c.submits || commit != 1 {
				t.Fatalf("state=%s commit=%d submits=%d, want %s and %d", state, commit, w.up.submits(), c.want, c.submits)
			}
		})
	}
}

// The process is stopped while Meta is still answering the submit.
func TestMetaSubmitInterrupted(t *testing.T) {
	w := newWorld(t)
	id := w.slot()
	w.proxy.SetToxic(chaos_toxiproxy.Toxic{Kind: latency, Delay: 3 * time.Second, MatchPath: submitPath})
	ctx, cancel := context.WithTimeout(context.Background(), 1200*time.Millisecond)
	defer cancel()
	if _, err := w.tick(ctx); err == nil {
		t.Fatal("expected an interrupted submit")
	}
	if w.proxy.Stats().LatencyInjected != 1 {
		t.Fatal("the pass did not reach the submit")
	}
	w.proxy.ClearToxic()
	for range 3 {
		_, _ = w.tick(context.Background())
	}
	if state, _ := w.status(id); state != "ACTION_REQUIRED" || w.up.submits() != 0 {
		t.Fatalf("state=%s submits=%d", state, w.up.submits())
	}
}

// Two passes compete for the same slots over a slow network, while one submit reply is lost.
func TestMetaCompetingPasses(t *testing.T) {
	w := newWorld(t)
	ids := []string{w.slot(), w.slot(), w.slot()}
	w.proxy.SetToxic(chaos_toxiproxy.Toxic{Kind: drop, MatchPath: submitPath, Remaining: 1})
	for range 3 {
		w.exec(`UPDATE publications SET next_retry_at=NULL`)
		var wg sync.WaitGroup
		for range 2 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				_, _ = w.service().Run(context.Background(), publisher.Options{})
			}()
		}
		wg.Wait()
	}
	count := map[string]int{}
	for _, id := range ids {
		state, _ := w.status(id)
		count[state]++
	}
	if count["PUBLISHED"] != 2 || count["ACTION_REQUIRED"] != 1 || w.up.submits() != 3 {
		t.Fatalf("lost or doubled slot: %v, submits=%d", count, w.up.submits())
	}
	w.up.mu.Lock()
	defer w.up.mu.Unlock()
	for id, n := range w.up.published {
		if n != 1 {
			t.Fatalf("container %s was submitted %d times", id, n)
		}
	}
}

// Every page request fails in every way, also in the middle of a run. All events arrive once.
func TestTrackerSyncUnderFaults(t *testing.T) {
	w := newWorld(t)
	ctx, id, now := context.Background(), w.slot(), time.Now()
	origin, slug := "https://"+trackerHost, strings.Repeat("a", 32)
	at := db.FormatTime(now.Add(-15 * time.Minute))
	w.exec(`UPDATE publications SET status='PUBLISHED', commit_point_reached=1, published_at=?, studio_visibility='public', tracker_origin=?, redirect_slug=? WHERE id=?`,
		db.FormatTime(now.Add(-30*time.Minute)), origin, slug, id)
	for i, c := range []string{"b", "c", "d"} {
		click := strings.Repeat(c, 32)
		w.up.events = append(w.up.events,
			db.TrackerEvent{Seq: int64(2*i + 1), Slug: slug, Kind: "click", Status: "approved", Click: click, Tx: click, At: at},
			db.TrackerEvent{Seq: int64(2*i + 2), Slug: slug, Kind: "conversion", Status: "approved", Click: click, Tx: strings.Repeat(c, 64), Cents: 1000, At: at})
	}
	client, err := tracker.New(w.cfg)
	w.check(err)
	revenue := func() (n, cents int64) {
		w.check(w.store.Reader().QueryRow(`SELECT count(*), coalesce(sum(amount_cents),0) FROM tracker_events WHERE kind='conversion'`).Scan(&n, &cents))
		return
	}
	cursor := func(want int64) {
		t.Helper()
		if got, err := w.store.TrackerCursor(ctx, origin); err != nil || got != want {
			t.Fatalf("cursor=%d want %d, %v", got, want, err)
		}
	}
	for _, kind := range []chaos_toxiproxy.ToxicKind{reset, drop} {
		w.proxy.SetToxic(chaos_toxiproxy.Toxic{Kind: kind, MatchPath: "/events"})
		if err := client.Sync(ctx, w.store); err == nil {
			t.Fatal(kind, "expected an error")
		}
		cursor(0)
	}
	if n, _ := revenue(); n != 0 || w.up.served == 0 {
		t.Fatal("a lost page was recorded")
	}
	// The first page arrives, then the connection breaks until the next run.
	w.proxy.SetToxic(chaos_toxiproxy.Toxic{Kind: latency, Delay: 300 * time.Millisecond, MatchPath: "/events"})
	short, cancel := context.WithTimeout(ctx, 450*time.Millisecond)
	err = client.Sync(short, w.store)
	cancel()
	if err == nil {
		t.Fatal("expected a break in the middle of the run")
	}
	cursor(2)
	w.proxy.SetToxic(chaos_toxiproxy.Toxic{Kind: latency, Delay: 20 * time.Millisecond, MatchPath: "/events"})
	for range 3 {
		w.check(client.Sync(ctx, w.store))
	}
	cursor(6)
	// A restored tracker that sends an old payment under a new number must not pay twice.
	w.proxy.ClearToxic()
	replay := w.up.events[1]
	replay.Seq = 7
	w.up.events = append(w.up.events, replay)
	_ = client.Sync(ctx, w.store)
	if n, cents := revenue(); n != 3 || cents != 3000 {
		t.Fatalf("revenue: %d conversions, %d cents", n, cents)
	}
	pl, err := w.store.Economics(ctx, "", now.Add(-15*time.Minute))
	if err != nil || len(pl.Accounts) != 1 || pl.Accounts[0].CPA != 3000 || pl.Accounts[0].Conversions != 3 {
		t.Fatalf("economics: %+v %v", pl.Accounts, err)
	}
}

// A slot claimed by a pass that lost its network before the commit point returns to the queue.
func TestClaimedSlotIsNotLost(t *testing.T) {
	w := newWorld(t)
	ctx, id := context.Background(), w.slot()
	ok, err := w.store.ClaimJob(ctx, db.TablePublications, id, "SCHEDULED", "PUBLISHING", "boot-1", time.Now())
	if err != nil || !ok {
		t.Fatal(ok, err)
	}
	if again, _ := w.store.ClaimJob(ctx, db.TablePublications, id, "SCHEDULED", "PUBLISHING", "boot-2", time.Now()); again {
		t.Fatal("two owners of one slot")
	}
	_, err = w.store.RecoverStartup(ctx, "boot-2", time.Now().Add(time.Hour))
	w.check(err)
	for range 2 {
		_, _ = w.tick(ctx)
	}
	if state, _ := w.status(id); state != "PUBLISHED" || w.up.submits() != 1 {
		t.Fatalf("state=%s submits=%d", state, w.up.submits())
	}
}
