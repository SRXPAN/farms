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
	if pub.RedirectSlug == nil || len(*pub.RedirectSlug) != 32 || pub.TrackerOrigin != "https://tracker.example" {
		t.Fatalf("Attach metadata missing: %+v", pub)
	}
	if !strings.Contains(pub.CaptionText, pub.TrackingURL) {
		t.Fatalf("expected appended tracking URL in caption: %q", pub.CaptionText)
	}
	// Verify HMAC matches Cloudflare Worker formula.
	mac := hmac.New(sha256.New, []byte(sign))
	_, _ = io.WriteString(mac, "brand_one/youtube/"+*pub.RedirectSlug+"\n"+offer)
	wantSuffix := "." + hex.EncodeToString(mac.Sum(nil)[:16])
	if !strings.HasSuffix(pub.TrackingURL, wantSuffix) {
		t.Fatalf("HMAC suffix mismatch: got %s want *%s", pub.TrackingURL, wantSuffix)
	}

	// Tampered offer must be rejected.
	pub2 := db.Publication{VariantID: "var_1", Platform: "youtube"}
	if err := valid.Attach(&pub2, "brand_one", "https://other.example/x", resolved); err == nil {
		t.Fatal("expected error when brand offer changed after variant rendering")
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
						{Seq: 2, Slug: slug, Kind: "conversion", Click: clickID, Tx: txHash, Cents: 1500, At: now},
					},
					"more": true,
				}
			} else {
				payload = map[string]any{
					"events": []db.TrackerEvent{
						{Seq: 3, Slug: slug, Kind: "refund", Click: clickID, Tx: txHash, Cents: 1500, At: now},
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
