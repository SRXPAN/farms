package server

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"farms/internal/db"
)

func TestEconomicsAndObservationEndpoints(t *testing.T) {
	srv, store, _ := newTestServer(t)
	ctx := context.Background()
	h := srv.Handler()
	now := time.Now().UTC().Truncate(time.Second)
	month := now.Format("2006-01")
	pubAt := now.Add(-25 * time.Hour)

	b, err := store.CreateBrand(ctx, db.Brand{Slug: "fin", Name: "Fin", Niche: "tech", Language: "en-US", MarketCountry: "US", TargetTimezone: "UTC"}, pubAt)
	if err != nil {
		t.Fatal(err)
	}
	acc, err := store.CreateAccount(ctx, db.PlatformAccount{BrandID: b.ID, Platform: "youtube", Handle: "@fin"}, pubAt)
	if err != nil {
		t.Fatal(err)
	}
	src, _, _ := store.AddOrGetSource(ctx, "https://youtu.be/fin12345678", pubAt)
	clip, _, _ := store.CreateOrGetClip(ctx, db.SourceClip{SourceID: src.ID, StartMs: 0, EndMs: 30000, RecipeID: "r"}, pubAt)
	v, _, _ := store.CreateOrGetVariant(ctx, db.Variant{ClipID: clip.ID, BrandID: b.ID, RecipeID: "r", Language: "en-US"}, pubAt)
	pub, _, err := store.CreateOrGetPublication(ctx, db.Publication{VariantID: v.ID, AccountID: acc.ID, Platform: "youtube", ScheduledAt: db.FormatTime(pubAt)}, pubAt)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Writer().Exec(`UPDATE publications SET status='PUBLISHED',studio_visibility='public',published_at=? WHERE id=?`, db.FormatTime(pubAt), pub.ID); err != nil {
		t.Fatal(err)
	}
	inTok, outTok := int64(500), int64(250)
	if err := store.RecordUsage(ctx, db.Usage{At: now, Brands: []string{b.ID}, Model: "m1", Input: &inTok, Output: &outTok, Success: true}); err != nil {
		t.Fatal(err)
	}

	// CSRF guard on mutating endpoints.
	if rec := do(t, h, "PUT", "/api/accounts/"+acc.ID+"/costs", map[string]any{"month": month, "proxy_cents": 100, "fixed_cents": 0}, func(r *http.Request) { r.Header.Del("X-Factory-UI") }); rec.Code != 403 {
		t.Fatalf("expected 403 without X-Factory-UI, got %d", rec.Code)
	}

	// Reject invalid month.
	if rec := do(t, h, "GET", "/api/economics?month=1999-01", nil, nil); rec.Code != 400 {
		t.Fatalf("expected 400 on old month, got %d", rec.Code)
	}

	// Set costs & payout.
	if rec := do(t, h, "PUT", "/api/accounts/"+acc.ID+"/costs", map[string]any{"month": month, "proxy_cents": 800, "fixed_cents": 200}, nil); rec.Code != 200 {
		t.Fatalf("PUT costs: %d %s", rec.Code, rec.Body.String())
	}
	if rec := do(t, h, "POST", "/api/accounts/"+acc.ID+"/payouts", map[string]any{"month": month, "reference": "yt_m1", "cents": 3000}, nil); rec.Code != 200 {
		t.Fatalf("POST payouts: %d %s", rec.Code, rec.Body.String())
	}

	// Read economics, find unpriced usage ID, settle it.
	rec := do(t, h, "GET", "/api/economics?month="+month, nil, nil)
	if rec.Code != 200 {
		t.Fatalf("GET economics: %d %s", rec.Code, rec.Body.String())
	}
	var econ db.Economics
	if err := json.Unmarshal(rec.Body.Bytes(), &econ); err != nil || len(econ.Unpriced) != 1 {
		t.Fatalf("expected 1 unpriced usage: %s err=%v", rec.Body.String(), err)
	}
	if rec := do(t, h, "POST", "/api/usage/settle", map[string]any{"id": econ.Unpriced[0].ID, "micro": 500000}, nil); rec.Code != 200 {
		t.Fatalf("POST settle: %d %s", rec.Code, rec.Body.String())
	}

	// Owner observation import endpoint.
	obs := map[string]any{"observed_at": pubAt.Add(24 * time.Hour).Format(time.RFC3339), "Views": 1200, "retention_bp": 5800, "subscribers_delta": 14}
	if rec := do(t, h, "POST", "/api/publications/"+pub.ID+"/observation", obs, nil); rec.Code != 200 {
		t.Fatalf("POST observation: %d %s", rec.Code, rec.Body.String())
	}

	rec = do(t, h, "GET", "/api/economics?month="+month, nil, nil)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"unknown":0`) || !strings.Contains(rec.Body.String(), `"payout_cents":3000`) {
		t.Fatalf("unexpected settled economics: %d %s", rec.Code, rec.Body.String())
	}
}
