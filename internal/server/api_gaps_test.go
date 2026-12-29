package server

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"farms/internal/db"
	"farms/internal/outbox"
)

func createBrand(t *testing.T, h http.Handler, slug, lang, country string) string {
	t.Helper()
	rec := do(t, h, "POST", "/api/brands", map[string]any{"slug": slug, "name": slug, "niche": "tech", "language": lang, "market_country": country}, nil)
	var b db.Brand
	if rec.Code != http.StatusCreated || json.Unmarshal(rec.Body.Bytes(), &b) != nil || b.ID == "" {
		t.Fatalf("brand: %d %s", rec.Code, rec.Body)
	}
	return b.ID
}

func TestReplicationRulesAPI(t *testing.T) {
	srv, store, _ := newTestServer(t)
	h := srv.Handler()
	from, to := createBrand(t, h, "src", "en-US", "US"), createBrand(t, h, "dst", "de-DE", "DE")
	rule := map[string]any{"source_brand_id": from, "target_brand_id": to, "min_views_24h": 5000, "min_views_48h": 10000, "enabled": true}
	rec := do(t, h, "POST", "/api/replication/rules", rule, nil)
	var saved db.ReplicationRule
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &saved) != nil || !saved.Enabled {
		t.Fatalf("save: %d %s", rec.Code, rec.Body)
	}
	rule["enabled"] = false
	if rec := do(t, h, "POST", "/api/replication/rules", rule, nil); rec.Code != http.StatusOK {
		t.Fatalf("switch off: %d %s", rec.Code, rec.Body)
	}
	rules, err := store.ListReplicationRules(context.Background())
	if err != nil || len(rules) != 1 || rules[0].Enabled {
		t.Fatalf("the switch must edit the same rule: %+v %v", rules, err)
	}
	for field, value := range map[string]any{"min_views_24h": 0, "target_brand_id": from, "source_brand_id": "brand_nope", "extra": 1} {
		bad := map[string]any{"source_brand_id": from, "target_brand_id": to, "min_views_24h": 1, "min_views_48h": 1, "enabled": true}
		bad[field] = value
		if rec := do(t, h, "POST", "/api/replication/rules", bad, nil); rec.Code != http.StatusBadRequest {
			t.Errorf("%s=%v must be rejected, got %d", field, value, rec.Code)
		}
	}
	if rec := do(t, h, "GET", "/api/replication/rules", nil, nil); !strings.Contains(rec.Body.String(), saved.ID) {
		t.Fatalf("list: %d %s", rec.Code, rec.Body)
	}
	for _, want := range []int{http.StatusOK, http.StatusNotFound} {
		if rec := do(t, h, "DELETE", "/api/replication/rules/"+saved.ID, nil, nil); rec.Code != want {
			t.Fatalf("delete: got %d, want %d", rec.Code, want)
		}
	}
}

func TestOfficialAPIChannelIsCreatedAndListsItsQueue(t *testing.T) {
	srv, store, root := newTestServer(t)
	h := srv.Handler()
	brand := createBrand(t, h, "meta", "en-US", "US")
	rec := do(t, h, "POST", "/api/accounts", map[string]any{"brand_id": brand, "platform": "instagram", "handle": "@ig",
		"publish_mode": "official_api", "default_visibility": "public"}, nil)
	var acc db.PlatformAccount
	if rec.Code != http.StatusCreated || json.Unmarshal(rec.Body.Bytes(), &acc) != nil {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	variant := seedVariantWithVideo(t, store, filepath.Join(root, "temp", "v", "video.mp4"))
	if _, _, err := store.CreateOrGetPublication(context.Background(), db.Publication{VariantID: variant, AccountID: acc.ID, Platform: "instagram",
		ScheduledAt: db.FormatTime(time.Now())}, time.Now()); err != nil {
		t.Fatal(err)
	}
	if body := do(t, h, "GET", "/api/publications", nil, nil).Body.String(); !strings.Contains(body, `"publish_mode":"official_api"`) {
		t.Fatalf("the queue of an API channel must be visible: %s", body)
	}
	if body := do(t, h, "GET", "/api/accounts", nil, nil).Body.String(); !strings.Contains(body, `"publish_mode":"official_api"`) {
		t.Fatalf("accounts: %s", body)
	}
}

func TestFeedPollRejectsABrokenBodyAndAcceptsNone(t *testing.T) {
	srv, _, _ := newTestServer(t)
	h := srv.Handler()
	if rec := do(t, h, "POST", "/api/feeds/poll", map[string]any{"auto_draft": "yes"}, nil); rec.Code != http.StatusBadRequest {
		t.Errorf("a broken body must not poll with defaults, got %d", rec.Code)
	}
	if rec := do(t, h, "POST", "/api/feeds/poll", map[string]any{"feed_id": "feed_gone"}, nil); rec.Code != http.StatusNotFound {
		t.Errorf("a feed that is gone must not poll the others, got %d", rec.Code)
	}
	if rec := do(t, h, "POST", "/api/feeds/poll", nil, nil); rec.Code != http.StatusOK {
		t.Errorf("an empty body means defaults, got %d %s", rec.Code, rec.Body)
	}
}

// Disk Guard expires temp/ while the exported package still holds the video.
func TestGalleryPlaysTheExportedCopyAfterTempIsGone(t *testing.T) {
	srv, store, root := newTestServer(t)
	h, ctx := srv.Handler(), context.Background()
	rendered := filepath.Join(root, "temp", "job", "video.mp4")
	id := seedVariantWithVideo(t, store, rendered)
	v, err := store.GetVariantView(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	acc, err := store.CreateAccount(ctx, db.PlatformAccount{BrandID: v.BrandID, Platform: "youtube", Handle: "@gallery"}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	pub, _, err := store.CreateOrGetPublication(ctx, db.Publication{VariantID: id, AccountID: acc.ID, Platform: "youtube", ScheduledAt: db.FormatTime(time.Now())}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	video := func() string {
		t.Helper()
		return do(t, h, "GET", "/api/variants?preview_id="+id, nil, nil).Body.String()
	}
	_ = os.Remove(rendered)
	if body := video(); !strings.Contains(body, `"has_video":false`) {
		t.Fatalf("neither copy exists yet: %s", body)
	}
	b, err := store.GetBrandByID(ctx, v.BrandID)
	if err != nil {
		t.Fatal(err)
	}
	dir, _, _, err := outbox.PackageDir(root, db.PublicationDetail{Publication: pub, TargetTimezone: b.TargetTimezone})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string]string{"video.mp4": "exported-copy", "cover.jpg": "jpg"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if body := video(); !strings.Contains(body, `"has_video":true`) {
		t.Fatalf("the exported copy must be offered: %s", body)
	}
	if _, err := store.Writer().Exec("UPDATE variants SET status='READY',duration_sec=37.6 WHERE id=?", id); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Writer().Exec("UPDATE publications SET status='EXPORTED' WHERE id=?", pub.ID); err != nil {
		t.Fatal(err)
	}
	// The package predates the render manifest and the structured QC report.
	for _, kind := range []string{"render", "qc"} {
		rec := do(t, h, "GET", "/api/studio/node?type="+kind, nil, nil)
		var node studioNode
		key := map[string]string{"render": "last", "qc": "selected"}[kind]
		if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &node) != nil {
			t.Fatalf("%s: %d %s", kind, rec.Code, rec.Body)
		}
		item, _ := node.Output[key].(map[string]any)
		if item["video"] != "/media/variant/"+id+"/video" || item["cover"] != "/media/variant/"+id+"/cover" {
			t.Errorf("%s did not resolve the exported copy: %v", kind, item)
		}
		if kind == "qc" {
			r, _ := item["report"].(map[string]any)
			if r["duration_sec"] != 37.6 || len(r) != 1 {
				t.Errorf("missing QC measurements must stay unknown: %v", r)
			}
		}
	}
	head, _, err := srv.canvasVideos(ctx, nil)
	if err != nil || head == nil || !head.HasVideo || head.Stage != "outbox" || head.Thumbnail != "/media/variant/"+id+"/cover" {
		t.Fatalf("HUD after cleanup: %+v %v", head, err)
	}
	if rec := do(t, h, "GET", "/media/variant/"+id+"/video", nil, nil); rec.Code != http.StatusOK || rec.Body.String() != "exported-copy" {
		t.Fatalf("media: %d %q", rec.Code, rec.Body)
	}
}
