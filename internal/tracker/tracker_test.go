package tracker

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"farms/internal/config"
	"farms/internal/db"
	"farms/internal/monetize"
	"farms/migrations"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestNewAndAttach(t *testing.T) {
	c, err := New(config.Config{})
	if err != nil || c.Origin != "" {
		t.Fatalf("empty config should disable tracker: %+v err=%v", c, err)
	}

	// Reject http, short keys, or duplicate keys.
	bad := config.Config{Extras: map[string]string{
		"TRACKER_ORIGIN":         "http://tracker.example",
		"TRACKER_SIGNING_SECRET": strings.Repeat("s", 32),
		"TRACKER_PULL_TOKEN":     strings.Repeat("p", 32),
	}}
	if _, err := New(bad); err == nil {
		t.Fatal("expected error for non-HTTPS origin")
	}
	dup := config.Config{Extras: map[string]string{
		"TRACKER_ORIGIN":         "https://tracker.example",
		"TRACKER_SIGNING_SECRET": strings.Repeat("k", 32),
		"TRACKER_PULL_TOKEN":     strings.Repeat("k", 32),
	}}
	if _, err := New(dup); err == nil {
		t.Fatal("expected error when signing secret equals pull token")
	}

	sign := strings.Repeat("s", 32)
	pull := strings.Repeat("p", 32)
	valid, err := New(config.Config{Extras: map[string]string{
		"TRACKER_ORIGIN":         "https://Tracker.Example/",
		"TRACKER_SIGNING_SECRET": sign,
		"TRACKER_PULL_TOKEN":     pull,
		"TRACKER_APPEND_CAPTION": "true",
	}})
	if err != nil || valid.Origin != "https://tracker.example" {
		t.Fatalf("New valid: %+v err=%v", valid, err)
	}

	offer := "https://store.example/buy?a=1"
	resolved, err := monetize.OfferURL(offer, "youtube", "tech", "var_1")
	if err != nil {
		t.Fatal(err)
	}
	pub := db.Publication{VariantID: "var_1", Platform: "youtube", CaptionText: "Watch now"}
	if err := valid.Attach(&pub, "brand_one", offer, resolved); err != nil {
		t.Fatalf("Attach: %v", err)
	}
	if pub.RedirectSlug == nil || len(*pub.RedirectSlug) != 32 || pub.TrackerOrigin != "https://tracker.example" || pub.TrackingURL == "" {
		t.Fatalf("Attach metadata missing: %+v", pub)
	}
	if pub.CaptionText != "Watch now" {
		t.Fatalf("YouTube Attach must NOT mutate CaptionText (non-clickable Shorts descriptions): %q", pub.CaptionText)
	}
	// Verify HMAC matches Cloudflare Worker formula.
	mac := hmac.New(sha256.New, []byte(sign))
	_, _ = io.WriteString(mac, "brand_one/youtube/"+*pub.RedirectSlug+"\n"+offer)
	wantSuffix := "." + hex.EncodeToString(mac.Sum(nil)[:16])
	if !strings.HasSuffix(pub.TrackingURL, wantSuffix) {
		t.Fatalf("HMAC suffix mismatch: got %s want *%s", pub.TrackingURL, wantSuffix)
	}

	// Non-YouTube platforms still append TrackingURL when TRACKER_APPEND_CAPTION=true.
	ttResolved, err := monetize.OfferURL(offer, "tiktok", "tech", "var_2")
	if err != nil {
		t.Fatal(err)
	}
	ttPub := db.Publication{VariantID: "var_2", Platform: "tiktok", CaptionText: "Watch now"}
	if err := valid.Attach(&ttPub, "brand_one", offer, ttResolved); err != nil {
		t.Fatalf("Attach tiktok: %v", err)
	}
	if !strings.Contains(ttPub.CaptionText, ttPub.TrackingURL) {
		t.Fatalf("expected appended tracking URL in non-YouTube caption: %q", ttPub.CaptionText)
	}

	// Tampered offer must be rejected.
	pub2 := db.Publication{VariantID: "var_1", Platform: "youtube"}
	if err := valid.Attach(&pub2, "brand_one", "https://other.example/x", resolved); err == nil {
		t.Fatal("expected error when brand offer changed after variant rendering")
	}
}

func TestNewAliasesAndPullOnly(t *testing.T) {
	pull := strings.Repeat("p", 32)
	pullOnly, err := New(config.Config{Extras: map[string]string{
		"TRACKER_API_URL":   "https://Api.Tracker.Example/",
		"TRACKER_API_TOKEN": pull,
	}})
	if err != nil || pullOnly.Origin != "https://api.tracker.example" || pullOnly.token != pull || pullOnly.sign != "" {
		t.Fatalf("pull-only alias config failed: %+v err=%v", pullOnly, err)
	}

	// Pull-only Attach must be a safe no-op without emitting weakly signed links.
	offer := "https://store.example/buy?a=1"
	resolved, _ := monetize.OfferURL(offer, "tiktok", "tech", "var_1")
	pub := db.Publication{VariantID: "var_1", Platform: "tiktok", CaptionText: "Watch"}
	if err := pullOnly.Attach(&pub, "brand_one", offer, resolved); err != nil {
		t.Fatalf("pull-only Attach err=%v", err)
	}
	if pub.TrackingURL != "" || pub.RedirectSlug != nil || pub.CaptionText != "Watch" {
		t.Fatalf("pull-only Attach must not sign links: %+v", pub)
	}

	// TRACKER_ORIGIN and TRACKER_PULL_TOKEN take precedence over TRACKER_API_* aliases.
	primaryToken := strings.Repeat("q", 32)
	precedence, err := New(config.Config{Extras: map[string]string{
		"TRACKER_ORIGIN":     "https://primary.example",
		"TRACKER_API_URL":    "https://fallback.example",
		"TRACKER_PULL_TOKEN": primaryToken,
		"TRACKER_API_TOKEN":  pull,
	}})
	if err != nil || precedence.Origin != "https://primary.example" || precedence.token != primaryToken {
		t.Fatalf("primary keys must take precedence: %+v err=%v", precedence, err)
	}

	// Signing secret equal to TRACKER_API_TOKEN must still be rejected.
	if _, err := New(config.Config{Extras: map[string]string{
		"TRACKER_API_URL":        "https://api.tracker.example",
		"TRACKER_API_TOKEN":      pull,
		"TRACKER_SIGNING_SECRET": pull,
	}}); err == nil {
		t.Fatal("expected error when signing secret equals TRACKER_API_TOKEN")
	}
}

func TestSyncPaginatedAndFailureMarksIncomplete(t *testing.T) {
	ctx := context.Background()
	store, err := db.Open(filepath.Join(t.TempDir(), "factory.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if err := store.MigrateFS(ctx, migrations.FS); err != nil {
		t.Fatal(err)
	}

	slug := strings.Repeat("a", 32)
	clickID := strings.Repeat("b", 32)
	txHash := strings.Repeat("c", 64)
	now := time.Now().UTC().Add(-time.Minute).Format(time.RFC3339Nano)
	pull := strings.Repeat("p", 32)
	origin := "https://tracker.example"

	failNext := false
	client := Client{
		Origin: origin,
		sign:   strings.Repeat("s", 32),
		token:  pull,
		transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			if req.Header.Get("Authorization") != "Bearer "+pull {
				return &http.Response{StatusCode: 401, Body: io.NopCloser(strings.NewReader(""))}, nil
			}
			if failNext {
				return &http.Response{StatusCode: 502, Body: io.NopCloser(strings.NewReader(""))}, nil
			}
			after := req.URL.Query().Get("after")
			var payload map[string]any
			if after == "0" {
				payload = map[string]any{
					"events": []db.TrackerEvent{
						{Seq: 1, Slug: slug, Kind: "click", Click: clickID, Tx: clickID, Cents: 0, At: now},
						{Seq: 2, Slug: slug, Kind: "conversion", Status: "approved", Click: clickID, Tx: txHash, Cents: 1500, At: now},
					},
					"more": true,
				}
			} else {
				payload = map[string]any{
					"events": []db.TrackerEvent{
						{Seq: 3, Slug: slug, Kind: "refund", Status: "refund", Click: clickID, Tx: txHash, Cents: 1500, At: now},
					},
					"more": false,
				}
			}
			raw, _ := json.Marshal(payload)
			return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(raw))}, nil
		}),
	}

	if err := client.Sync(ctx, store); err != nil {
		t.Fatalf("Sync: %v", err)
	}
	seq, err := store.TrackerCursor(ctx, origin)
	if err != nil || seq != 3 {
		t.Fatalf("cursor=%d err=%v, want 3", seq, err)
	}
	var count int
	if err := store.Reader().QueryRow("SELECT count(*) FROM tracker_events WHERE origin=?", origin).Scan(&count); err != nil || count != 3 {
		t.Fatalf("mirrored events=%d err=%v, want 3", count, err)
	}

	// Failure must flag incomplete=1 on tracker_cursor.
	failNext = true
	if err := client.Sync(ctx, store); err == nil {
		t.Fatal("expected Sync error on HTTP 502")
	}
	var inc int
	if err := store.Reader().QueryRow("SELECT incomplete FROM tracker_cursor WHERE origin=?", origin).Scan(&inc); err != nil || inc != 1 {
		t.Fatalf("incomplete=%d err=%v, want 1", inc, err)
	}
}

func TestSyncWithSummaryAndStatusField(t *testing.T) {
	ctx := context.Background()
	store, err := db.Open(filepath.Join(t.TempDir(), "factory.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if err := store.MigrateFS(ctx, migrations.FS); err != nil {
		t.Fatal(err)
	}

	slug := strings.Repeat("a", 32)
	clickID := strings.Repeat("b", 32)
	txHash := strings.Repeat("c", 64)
	now := time.Now().UTC().Add(-time.Minute).Format(time.RFC3339Nano)
	pull := strings.Repeat("p", 32)
	origin := "https://summary.example"

	client := Client{
		Origin: origin,
		token:  pull,
		transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			after := req.URL.Query().Get("after")
			if after == "0" {
				raw, _ := json.Marshal(map[string]any{
					"events": []map[string]any{
						{"seq": 1, "slug": slug, "kind": "click", "click_id": clickID, "tx_id": clickID, "amount_cents": 0, "status": "approved", "occurred_at": now},
						{"seq": 2, "slug": slug, "kind": "conversion", "click_id": clickID, "tx_id": txHash, "amount_cents": 2500, "status": "paid", "occurred_at": now},
					},
					"more": false,
				})
				return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(raw))}, nil
			}
			raw, _ := json.Marshal(map[string]any{"events": []any{}, "more": false})
			return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(raw))}, nil
		}),
	}

	sum, err := client.SyncWithSummary(ctx, store)
	if err != nil {
		t.Fatalf("SyncWithSummary: %v", err)
	}
	if sum.Origin != origin || sum.BeforeSeq != 0 || sum.AfterSeq != 2 || sum.Pulled != 2 {
		t.Fatalf("unexpected summary: %+v", sum)
	}

	var state string
	if err := store.Reader().QueryRow("SELECT status FROM tracker_events WHERE kind='conversion'").Scan(&state); err != nil || state != "paid" {
		t.Fatal("wire status lost", state, err)
	}

	// Subsequent empty sync preserves BeforeSeq=AfterSeq=2 and Pulled=0.
	sum2, err := client.SyncWithSummary(ctx, store)
	if err != nil {
		t.Fatalf("SyncWithSummary empty: %v", err)
	}
	if sum2.Origin != origin || sum2.BeforeSeq != 2 || sum2.AfterSeq != 2 || sum2.Pulled != 0 {
		t.Fatalf("unexpected second summary: %+v", sum2)
	}
}
