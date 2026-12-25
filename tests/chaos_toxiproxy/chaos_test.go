package chaos_toxiproxy_test

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"farms/internal/db"
	"farms/internal/models"
	"farms/migrations"
	"farms/tests/chaos_toxiproxy"
)

type mockUpstream struct {
	mu           sync.Mutex
	publishedIDs []string
	eventsServed int
	events       []db.TrackerEvent
	server       *httptest.Server
}

func newMockUpstream(events []db.TrackerEvent) *mockUpstream {
	u := &mockUpstream{events: events}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /publish", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			PublicationID string `json:"publication_id"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.PublicationID == "" {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		u.mu.Lock()
		u.publishedIDs = append(u.publishedIDs, body.PublicationID)
		u.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"status": "PUBLISHED", "post_url": "https://example.local/video/" + body.PublicationID})
	})
	mux.HandleFunc("GET /events", func(w http.ResponseWriter, _ *http.Request) {
		u.mu.Lock()
		u.eventsServed++
		snap := append([]db.TrackerEvent(nil), u.events...)
		u.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"events": snap, "more": false})
	})
	u.server = httptest.NewServer(mux)
	return u
}

func (u *mockUpstream) publishCount(pubID string) int {
	u.mu.Lock()
	defer u.mu.Unlock()
	n := 0
	for _, id := range u.publishedIDs {
		if id == pubID {
			n++
		}
	}
	return n
}

func (u *mockUpstream) servedCount() int {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.eventsServed
}

type chaosFixtures struct {
	store                               *db.Store
	brandID, accountID, sourceID, pubID string
	now                                 time.Time
}

func openChaosStore(t *testing.T) chaosFixtures {
	t.Helper()
	ctx := context.Background()
	store, err := db.Open(filepath.Join(t.TempDir(), "factory.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	if err := store.MigrateFS(ctx, migrations.FS); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	b, err := store.CreateBrand(ctx, db.Brand{Slug: "chaos", Name: "Chaos Brand", Niche: "tech", Language: "en-US", MarketCountry: "US", TargetTimezone: "UTC"}, now)
	if err != nil {
		t.Fatal(err)
	}
	acc, err := store.CreateAccount(ctx, db.PlatformAccount{BrandID: b.ID, Platform: "youtube", Handle: "@chaos_local", MaxPostsPerDay: 5}, now)
	if err != nil {
		t.Fatal(err)
	}
	src, _, err := store.AddOrGetSource(ctx, "https://youtu.be/chaos123456", now)
	if err != nil {
		t.Fatal(err)
	}
	pub := seedPublication(t, store, src.ID, b.ID, acc.ID, 0, 25000, now)
	return chaosFixtures{store: store, brandID: b.ID, accountID: acc.ID, sourceID: src.ID, pubID: pub.ID, now: now}
}

func seedPublication(t *testing.T, store *db.Store, srcID, brandID, accID string, startMs, endMs int64, now time.Time) db.Publication {
	t.Helper()
	ctx := context.Background()
	clip, _, err := store.CreateOrGetClip(ctx, db.SourceClip{SourceID: srcID, StartMs: startMs, EndMs: endMs, RecipeID: "long_talking_basic"}, now)
	if err != nil {
		t.Fatal(err)
	}
	v, _, err := store.CreateOrGetVariant(ctx, db.Variant{ClipID: clip.ID, BrandID: brandID, RecipeID: "long_talking_basic", Language: "en-US"}, now)
	if err != nil {
		t.Fatal(err)
	}
	pub, _, err := store.CreateOrGetPublication(ctx, db.Publication{VariantID: v.ID, AccountID: accID, Platform: "youtube", ScheduledAt: db.FormatTime(now)}, now)
	if err != nil {
		t.Fatal(err)
	}
	return pub
}

func newProxy(t *testing.T, upstreamURL string) *chaos_toxiproxy.FaultProxy {
	t.Helper()
	p, err := chaos_toxiproxy.NewFaultProxy(upstreamURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = p.Close() })
	return p
}

func postPublish(ctx context.Context, baseURL, pubID string) (*http.Response, error) {
	body, _ := json.Marshal(map[string]string{"publication_id": pubID})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/publish", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	return (&http.Client{Transport: &http.Transport{DisableKeepAlives: true}}).Do(req)
}

func pullEvents(ctx context.Context, baseURL string, after int64) ([]db.TrackerEvent, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("%s/events?after=%d", baseURL, after), nil)
	if err != nil {
		return nil, err
	}
	resp, err := (&http.Client{Transport: &http.Transport{DisableKeepAlives: true}}).Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	var payload struct {
		Events []db.TrackerEvent `json:"events"`
	}
	return payload.Events, json.Unmarshal(raw, &payload)
}

func readPubState(t *testing.T, store *db.Store, pubID string) (status, errCode string, commitPoint, retries int, nextRetry string) {
	t.Helper()
	var code, nr *string
	if err := store.Reader().QueryRow(
		`SELECT status, error_code, commit_point_reached, retry_count, next_retry_at FROM publications WHERE id=?`, pubID,
	).Scan(&status, &code, &commitPoint, &retries, &nr); err != nil {
		t.Fatal(err)
	}
	if code != nil {
		errCode = *code
	}
	if nr != nil {
		nextRetry = *nr
	}
	return status, errCode, commitPoint, retries, nextRetry
}

func TestFaultProxyRejectsNonLoopback(t *testing.T) {
	if _, err := chaos_toxiproxy.NewFaultProxy("https://example.com"); err == nil {
		t.Fatal("expected FaultProxy to reject non-loopback upstream")
	}
}

func TestChaosZeroDoublePublications(t *testing.T) {
	ctx := context.Background()
	fx := openChaosStore(t)
	up := newMockUpstream(nil)
	defer up.server.Close()
	proxy := newProxy(t, up.server.URL)

	// Claim and cross commit point right before HTTP submit.
	if ok, err := fx.store.ClaimJob(ctx, db.TablePublications, fx.pubID, "SCHEDULED", "PUBLISHING", "boot-1", fx.now); err != nil || !ok {
		t.Fatalf("ClaimJob: ok=%v err=%v", ok, err)
	}
	if err := fx.store.MarkPublicationCommitPoint(ctx, fx.pubID, fx.now); err != nil {
		t.Fatal(err)
	}
	// Toxic 3: upstream accepts and persists publish, then proxy drops client TCP socket.
	proxy.SetToxic(chaos_toxiproxy.Toxic{Kind: chaos_toxiproxy.ToxicDropResponseAfterAccept, MatchPath: "/publish"})
	if _, err := postPublish(ctx, proxy.URL(), fx.pubID); err == nil {
		t.Fatal("expected transport error when response is dropped after accept")
	}
	if got := up.publishCount(fx.pubID); got != 1 {
		t.Fatalf("upstream accepted count=%d, want 1", got)
	}
	next, err := fx.store.RecordFailure(ctx, db.TablePublications, fx.pubID, "PUBLISHING", models.CoreErrTransient, "reset after commit", fx.now)
	if err != nil {
		t.Fatal(err)
	}
	st, code, cp, _, _ := readPubState(t, fx.store, fx.pubID)
	if next != "NEEDS_HUMAN" || st != "NEEDS_HUMAN" || code != "VERIFY_IF_PUBLISHED" || cp != 1 {
		t.Fatalf("unexpected post-commit state: next=%s status=%s code=%s commit=%d", next, st, code, cp)
	}
	if reClaimed, _ := fx.store.ClaimJob(ctx, db.TablePublications, fx.pubID, "SCHEDULED", "PUBLISHING", "boot-2", fx.now.Add(time.Hour)); reClaimed {
		t.Fatal("post-commit slot must never be re-claimed as SCHEDULED")
	}

	// Toxic 1: latency exceeds client timeout after commit point; RecoverStartup routes to NEEDS_HUMAN(VERIFY_IF_PUBLISHED).
	pub2 := seedPublication(t, fx.store, fx.sourceID, fx.brandID, fx.accountID, 26000, 50000, fx.now)
	if ok, err := fx.store.ClaimJob(ctx, db.TablePublications, pub2.ID, "SCHEDULED", "PUBLISHING", "boot-1", fx.now); err != nil || !ok {
		t.Fatalf("claim pub2: ok=%v err=%v", ok, err)
	}
	if err := fx.store.MarkPublicationCommitPoint(ctx, pub2.ID, fx.now); err != nil {
		t.Fatal(err)
	}
	proxy.SetToxic(chaos_toxiproxy.Toxic{Kind: chaos_toxiproxy.ToxicLatency, Delay: 120 * time.Millisecond, MatchPath: "/publish"})
	shortCtx, cancel := context.WithTimeout(ctx, 30*time.Millisecond)
	_, err = postPublish(shortCtx, proxy.URL(), pub2.ID)
	cancel()
	if err == nil {
		t.Fatal("expected timeout under latency toxic")
	}
	rep, err := fx.store.RecoverStartup(ctx, "boot-2", fx.now.Add(time.Minute))
	if err != nil || rep.Check < 1 {
		t.Fatalf("RecoverStartup: %+v err=%v", rep, err)
	}
	if st2, code2, _, _, _ := readPubState(t, fx.store, pub2.ID); st2 != "NEEDS_HUMAN" || code2 != "VERIFY_IF_PUBLISHED" {
		t.Fatalf("RecoverStartup state=%s code=%s, want NEEDS_HUMAN/VERIFY_IF_PUBLISHED", st2, code2)
	}
	if up.publishCount(fx.pubID) != 1 {
		t.Fatalf("double publication detected for %s", fx.pubID)
	}
}

func TestChaosZeroDoubleRevenue(t *testing.T) {
	ctx := context.Background()
	fx := openChaosStore(t)
	slug, clickID, txHash := strings.Repeat("a", 32), strings.Repeat("b", 32), strings.Repeat("c", 64)
	eventAt := db.FormatTime(fx.now.Add(-15 * time.Minute))
	const origin = "https://chaos.tracker.local"

	if err := fx.store.WithWriteTx(ctx, func(c *sql.Conn) error {
		_, err := c.ExecContext(ctx,
			`UPDATE publications SET status='PUBLISHED', published_at=?, studio_visibility='public', tracker_origin=?, redirect_slug=? WHERE id=?`,
			db.FormatTime(fx.now.Add(-30*time.Minute)), origin, slug, fx.pubID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	events := []db.TrackerEvent{
		{Seq: 1, Slug: slug, Kind: "click", Status: "approved", Click: clickID, Tx: clickID, Cents: 0, At: eventAt},
		{Seq: 2, Slug: slug, Kind: "conversion", Status: "approved", Click: clickID, Tx: txHash, Cents: 2500, At: eventAt},
	}
	up := newMockUpstream(events)
	defer up.server.Close()
	proxy := newProxy(t, up.server.URL)

	// 1. Reset before upstream -> 0 upstream hits, cursor untouched.
	proxy.SetToxic(chaos_toxiproxy.Toxic{Kind: chaos_toxiproxy.ToxicResetBeforeUpstream, MatchPath: "/events"})
	if _, err := pullEvents(ctx, proxy.URL(), 0); err == nil || up.servedCount() != 0 {
		t.Fatalf("reset check failed: err=%v served=%d", err, up.servedCount())
	}
	// 2. Drop response after upstream accepts -> served=1, client errors, cursor stays 0.
	proxy.SetToxic(chaos_toxiproxy.Toxic{Kind: chaos_toxiproxy.ToxicDropResponseAfterAccept, MatchPath: "/events"})
	if _, err := pullEvents(ctx, proxy.URL(), 0); err == nil || up.servedCount() != 1 {
		t.Fatalf("drop-after-accept check failed: err=%v served=%d", err, up.servedCount())
	}
	if cur, _ := fx.store.TrackerCursor(ctx, origin); cur != 0 {
		t.Fatalf("cursor advanced after dropped response: %d", cur)
	}
	// 3. Latency toxic -> succeeds and records exact 1x revenue (2500 cents).
	proxy.SetToxic(chaos_toxiproxy.Toxic{Kind: chaos_toxiproxy.ToxicLatency, Delay: 50 * time.Millisecond, MatchPath: "/events"})
	gotEvents, err := pullEvents(ctx, proxy.URL(), 0)
	if err != nil {
		t.Fatalf("pull under latency failed: %v", err)
	}
	if err := fx.store.MirrorPage(ctx, origin, 0, gotEvents, false, fx.now); err != nil {
		t.Fatalf("MirrorPage failed: %v", err)
	}
	// 4. Replay exact page and tampered duplicate tx_id -> both rejected, revenue remains 1x.
	proxy.ClearToxic()
	dupEvents, err := pullEvents(ctx, proxy.URL(), 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := fx.store.MirrorPage(ctx, origin, 0, dupEvents, false, fx.now); err == nil {
		t.Fatal("expected duplicate replay page to be rejected")
	}
	tampered := []db.TrackerEvent{{Seq: 5, Slug: slug, Kind: "conversion", Status: "approved", Click: clickID, Tx: txHash, Cents: 9999, At: eventAt}}
	if err := fx.store.MirrorPage(ctx, origin, 2, tampered, false, fx.now); err == nil {
		t.Fatal("expected conflicting duplicate tx_id to be rejected")
	}

	var convCount int
	var sumCents int64
	if err := fx.store.Reader().QueryRow(`SELECT count(*), coalesce(sum(amount_cents),0) FROM tracker_events WHERE origin=? AND kind='conversion'`, origin).Scan(&convCount, &sumCents); err != nil {
		t.Fatal(err)
	}
	if convCount != 1 || sumCents != 2500 {
		t.Fatalf("double revenue detected: convCount=%d sumCents=%d", convCount, sumCents)
	}
	pl, err := fx.store.Economics(ctx, "", fx.now)
	if err != nil || len(pl.Accounts) != 1 || pl.Accounts[0].CPA != 2500 || pl.Accounts[0].Conversions != 1 {
		t.Fatalf("unexpected economics ledger: %+v err=%v", pl, err)
	}
}

func TestChaosZeroLostTasks(t *testing.T) {
	ctx := context.Background()
	fx := openChaosStore(t)
	up := newMockUpstream(nil)
	defer up.server.Close()
	proxy := newProxy(t, up.server.URL)

	// Claim BEFORE commit point (commit_point_reached = 0).
	if ok, err := fx.store.ClaimJob(ctx, db.TablePublications, fx.pubID, "SCHEDULED", "PUBLISHING", "boot-1", fx.now); err != nil || !ok {
		t.Fatalf("ClaimJob: ok=%v err=%v", ok, err)
	}
	// Toxic 2: reset TCP connection before upstream receives request.
	proxy.SetToxic(chaos_toxiproxy.Toxic{Kind: chaos_toxiproxy.ToxicResetBeforeUpstream, MatchPath: "/publish"})
	if _, err := postPublish(ctx, proxy.URL(), fx.pubID); err == nil || up.publishCount(fx.pubID) != 0 {
		t.Fatalf("reset check failed: err=%v count=%d", err, up.publishCount(fx.pubID))
	}
	next, err := fx.store.RecordFailure(ctx, db.TablePublications, fx.pubID, "PUBLISHING", models.CoreErrTransient, "tcp reset before commit", fx.now)
	if err != nil {
		t.Fatal(err)
	}
	st, _, cp, retries, nextRetry := readPubState(t, fx.store, fx.pubID)
	if next != "SCHEDULED" || st != "SCHEDULED" || cp != 0 || retries != 1 || nextRetry == "" {
		t.Fatalf("expected safe retry checkpoint: next=%s status=%s commit=%d retries=%d nextRetry=%s", next, st, cp, retries, nextRetry)
	}

	// Network recovers -> re-claim after backoff, commit, and publish exactly once.
	proxy.ClearToxic()
	retryAt := fx.now.Add(10 * time.Minute)
	if ok, err := fx.store.ClaimJob(ctx, db.TablePublications, fx.pubID, "SCHEDULED", "PUBLISHING", "boot-2", retryAt); err != nil || !ok {
		t.Fatalf("re-claim failed: ok=%v err=%v", ok, err)
	}
	if err := fx.store.MarkPublicationCommitPoint(ctx, fx.pubID, retryAt); err != nil {
		t.Fatal(err)
	}
	resp, err := postPublish(ctx, proxy.URL(), fx.pubID)
	if err != nil {
		t.Fatalf("publish after recovery failed: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d", resp.StatusCode)
	}
	if err := fx.store.AdvanceStatus(ctx, db.TablePublications, fx.pubID, "PUBLISHING", "PUBLISHED", retryAt); err != nil {
		t.Fatal(err)
	}
	if st, _, cp, _, _ = readPubState(t, fx.store, fx.pubID); st != "PUBLISHED" || cp != 1 || up.publishCount(fx.pubID) != 1 {
		t.Fatalf("task did not complete cleanly once: status=%s commit=%d upstream=%d", st, cp, up.publishCount(fx.pubID))
	}
}
