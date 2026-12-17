package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"farms/internal/db"
	"farms/internal/monetize"
	"farms/internal/orchestrator"
	"farms/internal/replication"
)

func seedF2ReplicationHit(t *testing.T, ctx context.Context, store *db.Store, root, brandID, accID, query, angle string, views int64, now time.Time) db.Publication {
	t.Helper()
	topic, err := store.CreateTopic(ctx, brandID, query, []string{"2026"}, now)
	if err != nil {
		t.Fatal(err)
	}
	shotDir := filepath.Join(root, "data", "assets", "topics", topic.ID, "shots")
	if err := os.MkdirAll(shotDir, 0o755); err != nil {
		t.Fatal(err)
	}
	toIns := make([]db.TopicShot, 6)
	scenes := make([]map[string]any, 6)
	for i := range toIns {
		fp := filepath.Join(shotDir, fmt.Sprintf("shot_%d.mp4", i))
		if err := os.WriteFile(fp, []byte("mp4-data"), 0o644); err != nil {
			t.Fatal(err)
		}
		dh := sha256.Sum256([]byte(fmt.Sprintf("d:%s:%d", query, i)))
		ph := sha256.Sum256([]byte(fmt.Sprintf("p:%s:%d", query, i)))
		toIns[i] = db.TopicShot{
			SourceURL: "https://youtu.be/hit123", SourceTitle: "Viral Hit", FilePath: fp,
			ThumbPath: fp + ".jpg", DurationMs: 3000,
			DHash: hex.EncodeToString(dh[:8]), PHash: hex.EncodeToString(ph[:8]),
		}
		scenes[i] = map[string]any{
			"narration": "This workflow scales content creation quickly for modern teams.",
			"shot":      i + 1,
			"mood":      "tense",
		}
	}
	shots, err := store.InsertTopicShots(ctx, topic.ID, toIns, now)
	if err != nil || len(shots) != 6 {
		t.Fatalf("InsertTopicShots: len=%d err=%v", len(shots), err)
	}
	verdicts := make([]db.ShotVerdict, len(shots))
	shotIDs := make([]string, len(shots))
	for i, sh := range shots {
		verdicts[i] = db.ShotVerdict{ShotID: sh.ID, Tags: []string{"city", "tech"}, IsClean: true}
		shotIDs[i] = sh.ID
	}
	if err := store.ApplyShotVerdicts(ctx, verdicts); err != nil {
		t.Fatal(err)
	}
	rawScript, _ := json.Marshal(map[string]any{
		"angle_title":  angle,
		"hook_summary": "How the workflow works",
		"hook_text":    "Why this workflow changed everything",
		"caption_text": "Watch how the system works for the team.",
		"hashtags":     []string{"#ai"},
		"scenes":       scenes,
		"shot_ids":     shotIDs,
		"topic_id":     topic.ID,
	})
	v, err := store.CreateStoryboard(ctx, topic, db.Storyboard{
		VoiceID: "en-US-AndrewNeural", Script: string(rawScript), Preset: monetize.Short40,
		AngleTitle: angle, HookSummary: "How the workflow works", ShotIDs: shotIDs,
	}, now)
	if err != nil {
		t.Fatal(err)
	}
	pub, _, err := store.CreateOrGetPublication(ctx, db.Publication{
		VariantID: v.ID, AccountID: accID, Platform: "youtube", ScheduledAt: db.FormatTime(now),
	}, now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Writer().Exec(`UPDATE publications SET status='PUBLISHED', studio_visibility='public', published_at=? WHERE id=?`,
		db.FormatTime(now), pub.ID); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveMetric(ctx, pub.ID, db.Metric{Views: &views}, nil, now.Add(30*time.Hour)); err != nil {
		t.Fatal(err)
	}
	return pub
}

func TestGrowthF2HTTPAPI(t *testing.T) {
	srv, store, root := newTestServer(t)
	if err := os.CopyFS(filepath.Join(root, "config"), os.DirFS("../../config")); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)

	var llmCalls atomic.Int32
	mockLLM := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		llmCalls.Add(1)
		scenes := make([]map[string]any, 6)
		for i := range scenes {
			scenes[i] = map[string]any{
				"narration": "Este es el flujo de trabajo para los equipos que crean videos en la ciudad.",
				"shot":      i + 1,
				"mood":      "tense",
			}
		}
		reply, _ := json.Marshal(map[string]any{
			"angle_title":  "Ángulo Viral ES",
			"hook_summary": "Por qué este flujo cambia todo el sistema.",
			"hook_text":    "Por qué el nuevo sistema es clave para ti",
			"caption_text": "Este es el método que funciona para los equipos de contenido.",
			"hashtags":     []string{"#ia"},
			"scenes":       scenes,
		})
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []any{map[string]any{"message": map[string]string{"content": string(reply)}}},
		})
	}))
	defer mockLLM.Close()

	envContent := fmt.Sprintf("LLM_PROVIDER=openai\nLLM_BASE_URL=%s/v1\nLLM_API_KEY=sk-test-key\nLLM_MODEL=gpt-4o-mini\nHARDWARE_DEVICE=cpu\n", mockLLM.URL)
	if err := os.WriteFile(filepath.Join(root, ".env"), []byte(envContent), 0o600); err != nil {
		t.Fatal(err)
	}

	h := srv.Handler()

	// Seed source and target brands.
	bSrc, err := store.CreateBrand(ctx, db.Brand{
		Slug: "src_en", Name: "Source EN", Niche: "tech", Language: "en-US", MarketCountry: "US", TargetTimezone: "UTC", VoiceID: "en-US-AndrewNeural",
	}, now)
	if err != nil {
		t.Fatal(err)
	}
	bTgt, err := store.CreateBrand(ctx, db.Brand{
		Slug: "tgt_es", Name: "Target ES", Niche: "tech", Language: "es-ES", MarketCountry: "ES", TargetTimezone: "Europe/Madrid", VoiceID: "es-ES-AlvaroNeural",
	}, now)
	if err != nil {
		t.Fatal(err)
	}
	accSrc, err := store.CreateAccount(ctx, db.PlatformAccount{BrandID: bSrc.ID, Platform: "youtube", Handle: "@src_en"}, now)
	if err != nil {
		t.Fatal(err)
	}

	// 1. CSRF guard protects all mutating routes.
	for _, tc := range []struct {
		method string
		path   string
		body   any
	}{
		{http.MethodPost, "/api/replication/clone", map[string]string{"source_publication_id": "pub_1", "target_brand_id": bTgt.ID}},
		{http.MethodPost, "/api/brands/" + bTgt.ID + "/offers", map[string]any{"title": "VPN", "url": "https://example.com"}},
		{http.MethodDelete, "/api/brands/" + bTgt.ID + "/offers/off_1", nil},
		{http.MethodPost, "/api/brands/" + bTgt.ID + "/biopage/build", nil},
		{http.MethodPost, "/api/devices/dev_1/proxy", map[string]string{"action": "apply"}},
	} {
		if rec := do(t, h, tc.method, tc.path, tc.body, func(r *http.Request) { r.Header.Del("X-Factory-UI") }); rec.Code != http.StatusForbidden {
			t.Fatalf("%s %s without X-Factory-UI: got %d, want 403", tc.method, tc.path, rec.Code)
		}
		if rec := do(t, h, tc.method, tc.path, tc.body, func(r *http.Request) { r.Header.Set("Origin", "http://evil.example") }); rec.Code != http.StatusForbidden {
			t.Fatalf("%s %s cross-origin: got %d, want 403", tc.method, tc.path, rec.Code)
		}
	}

	// 2. GET /api/replication/hits empty + query validation.
	rec := do(t, h, http.MethodGet, "/api/replication/hits", nil, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/replication/hits empty: %d %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"hits":[]`) || !strings.Contains(rec.Body.String(), `"replications":[]`) {
		t.Fatalf("expected non-nil empty arrays, got %s", rec.Body.String())
	}
	if bad := do(t, h, http.MethodGet, "/api/replication/hits?min24=oops", nil, nil); bad.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid min24, got %d", bad.Code)
	}

	// Seed a viral public hit and test hits + clone.
	pub := seedF2ReplicationHit(t, ctx, store, root, bSrc.ID, accSrc.ID, "AI Agents", "Fast Agents", 7500, now.Add(-36*time.Hour))
	rec = do(t, h, http.MethodGet, "/api/replication/hits?min24=5000&min48=5000", nil, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/replication/hits seeded: %d %s", rec.Code, rec.Body.String())
	}
	var hitsResp struct {
		Hits         []db.PublicHit          `json:"hits"`
		Replications []db.VariantReplication `json:"replications"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &hitsResp); err != nil || len(hitsResp.Hits) != 1 || hitsResp.Hits[0].PublicationID != pub.ID {
		t.Fatalf("unexpected hits response: %s err=%v", rec.Body.String(), err)
	}

	// 3. POST /api/replication/clone (happy path -> 201, idempotent -> 200, error -> 400).
	if bad := do(t, h, http.MethodPost, "/api/replication/clone", map[string]string{
		"source_publication_id": pub.ID, "target_brand_id": bSrc.ID,
	}, nil); bad.Code != http.StatusBadRequest {
		t.Fatalf("clone to same brand must return 400, got %d %s", bad.Code, bad.Body.String())
	}
	if bad := do(t, h, http.MethodPost, "/api/replication/clone", map[string]string{
		"source_publication_id": "bad/id", "target_brand_id": bTgt.ID,
	}, nil); bad.Code != http.StatusBadRequest {
		t.Fatalf("clone with invalid id must return 400, got %d", bad.Code)
	}

	rec = do(t, h, http.MethodPost, "/api/replication/clone", map[string]string{
		"source_publication_id": pub.ID, "target_brand_id": bTgt.ID,
	}, nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST /api/replication/clone: got %d, want 201: %s", rec.Code, rec.Body.String())
	}
	var cloneRes replication.CloneResult
	if err := json.Unmarshal(rec.Body.Bytes(), &cloneRes); err != nil || cloneRes.Reused || cloneRes.TargetVariantID == "" {
		t.Fatalf("unexpected clone result: %+v err=%v", cloneRes, err)
	}
	if llmCalls.Load() != 1 {
		t.Fatalf("expected 1 LLM call, got %d", llmCalls.Load())
	}

	// Second call is idempotent and returns 200 with Reused=true.
	rec = do(t, h, http.MethodPost, "/api/replication/clone", map[string]string{
		"source_publication_id": pub.ID, "target_brand_id": bTgt.ID,
	}, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("idempotent clone: got %d, want 200: %s", rec.Code, rec.Body.String())
	}
	var reusedRes replication.CloneResult
	if err := json.Unmarshal(rec.Body.Bytes(), &reusedRes); err != nil || !reusedRes.Reused || reusedRes.TargetVariantID != cloneRes.TargetVariantID {
		t.Fatalf("unexpected reused result: %+v err=%v", reusedRes, err)
	}
	if llmCalls.Load() != 1 {
		t.Fatalf("idempotent clone must not call LLM again, calls=%d", llmCalls.Load())
	}

	rec = do(t, h, http.MethodGet, "/api/replication/hits", nil, nil)
	_ = json.Unmarshal(rec.Body.Bytes(), &hitsResp)
	if len(hitsResp.Replications) != 1 || hitsResp.Replications[0].Status != "CREATED" {
		t.Fatalf("expected CREATED replication in hits response: %+v", hitsResp.Replications)
	}

	// 4. GET/POST/DELETE /api/brands/{id}/offers.
	rec = do(t, h, http.MethodGet, "/api/brands/"+bTgt.ID+"/offers", nil, nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"offers":[]`) {
		t.Fatalf("empty offers list: %d %s", rec.Code, rec.Body.String())
	}
	if bad := do(t, h, http.MethodPost, "/api/brands/"+bTgt.ID+"/offers", map[string]any{
		"title": "Bad URL", "url": "http://example.com",
	}, nil); bad.Code != http.StatusBadRequest {
		t.Fatalf("non-HTTPS offer must return 400, got %d", bad.Code)
	}

	rec = do(t, h, http.MethodPost, "/api/brands/"+bTgt.ID+"/offers", map[string]any{
		"title": "Nord Tool", "description": "Save 30%", "url": "https://example.com/nord", "badge": "TOP", "sort_order": 1,
	}, nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create offer: %d %s", rec.Code, rec.Body.String())
	}
	var offer1 db.BrandOffer
	if err := json.Unmarshal(rec.Body.Bytes(), &offer1); err != nil || offer1.ID == "" || !offer1.Active {
		t.Fatalf("created offer mismatch (active should default to true): %+v err=%v", offer1, err)
	}

	inactive := false
	rec = do(t, h, http.MethodPost, "/api/brands/"+bTgt.ID+"/offers", map[string]any{
		"title": "Hidden Offer", "url": "https://example.com/hidden", "active": inactive,
	}, nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create inactive offer: %d %s", rec.Code, rec.Body.String())
	}
	var offer2 db.BrandOffer
	_ = json.Unmarshal(rec.Body.Bytes(), &offer2)

	rec = do(t, h, http.MethodGet, "/api/brands/"+bTgt.ID+"/offers", nil, nil)
	var offersResp struct {
		Offers []db.BrandOffer `json:"offers"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &offersResp); err != nil || len(offersResp.Offers) != 2 {
		t.Fatalf("list offers: %d %s err=%v", rec.Code, rec.Body.String(), err)
	}

	// 5. POST /api/brands/{id}/biopage/build.
	rec = do(t, h, http.MethodPost, "/api/brands/"+bTgt.ID+"/biopage/build", nil, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("build biopage: %d %s", rec.Code, rec.Body.String())
	}
	var buildResp struct {
		BrandID     string `json:"brand_id"`
		BrandSlug   string `json:"brand_slug"`
		Path        string `json:"path"`
		OffersCount int    `json:"offers_count"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &buildResp); err != nil {
		t.Fatalf("decode biopage response: %v", err)
	}
	if buildResp.BrandID != bTgt.ID || buildResp.BrandSlug != bTgt.Slug || buildResp.OffersCount != 1 || buildResp.Path == "" {
		t.Fatalf("unexpected biopage build response: %+v", buildResp)
	}
	htmlRaw, err := os.ReadFile(buildResp.Path)
	if err != nil || !strings.Contains(string(htmlRaw), "Nord Tool") || strings.Contains(string(htmlRaw), "Hidden Offer") {
		t.Fatalf("biopage HTML mismatch: err=%v body=%s", err, string(htmlRaw))
	}
	if miss := do(t, h, http.MethodPost, "/api/brands/br_missing/biopage/build", nil, nil); miss.Code != http.StatusNotFound {
		t.Fatalf("missing brand biopage build must return 404, got %d", miss.Code)
	}

	// Delete offer -> 200, second delete -> 404.
	if rec := do(t, h, http.MethodDelete, "/api/brands/"+bTgt.ID+"/offers/"+offer2.ID, nil, nil); rec.Code != http.StatusOK {
		t.Fatalf("delete offer: %d %s", rec.Code, rec.Body.String())
	}
	if rec := do(t, h, http.MethodDelete, "/api/brands/"+bTgt.ID+"/offers/"+offer2.ID, nil, nil); rec.Code != http.StatusNotFound {
		t.Fatalf("delete missing offer must return 404, got %d", rec.Code)
	}

	// 6. POST /api/devices/{id}/proxy.
	var proxyActions []string
	var lastHostPort string
	srv.devExec = func(_ context.Context, _ string, _ string, _ []orchestrator.LockKey, _ func(context.Context) error, _ string, payload map[string]any) (map[string]any, error) {
		act, _ := payload["action"].(string)
		proxyActions = append(proxyActions, act)
		switch act {
		case "scan":
			return map[string]any{
				"devices": []map[string]any{
					{"serial": "PIX2", "state": "device", "model": "Pixel_8", "android_version": "15"},
				},
			}, nil
		case "set_proxy":
			lastHostPort, _ = payload["host_port"].(string)
			return map[string]any{"ok": true}, nil
		case "clear_proxy":
			return map[string]any{"ok": true}, nil
		}
		return nil, nil
	}
	rec = do(t, h, http.MethodPost, "/api/devices/scan", nil, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("scan devices: %d %s", rec.Code, rec.Body.String())
	}
	var scanResp struct {
		Devices []db.AndroidDeviceView `json:"devices"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &scanResp)
	if len(scanResp.Devices) != 1 {
		t.Fatalf("expected 1 device, got %+v", scanResp.Devices)
	}
	devID := scanResp.Devices[0].ID

	rec = do(t, h, http.MethodPut, "/api/devices/"+devID, db.DeviceMetaUpdate{
		Label: "Pixel-Proxy", Status: "ONLINE", ProxyEnvKey: "PROXY_US_1", WiFiProxyHost: "127.0.0.1", WiFiProxyPort: 10808,
	}, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("update device proxy meta: %d %s", rec.Code, rec.Body.String())
	}

	if bad := do(t, h, http.MethodPost, "/api/devices/"+devID+"/proxy", map[string]string{"action": "bogus"}, nil); bad.Code != http.StatusBadRequest {
		t.Fatalf("invalid proxy action must return 400, got %d", bad.Code)
	}
	if miss := do(t, h, http.MethodPost, "/api/devices/dev_missing/proxy", map[string]string{"action": "apply"}, nil); miss.Code != http.StatusNotFound {
		t.Fatalf("missing device proxy must return 404, got %d", miss.Code)
	}

	rec = do(t, h, http.MethodPost, "/api/devices/"+devID+"/proxy", map[string]string{"action": "apply"}, nil)
	if rec.Code != http.StatusOK || lastHostPort != "127.0.0.1:10808" {
		t.Fatalf("apply proxy: code=%d host_port=%q body=%s", rec.Code, lastHostPort, rec.Body.String())
	}
	var devResp db.AndroidDevice
	if err := json.Unmarshal(rec.Body.Bytes(), &devResp); err != nil || devResp.WiFiProxyHost != "127.0.0.1" || devResp.WiFiProxyPort != 10808 {
		t.Fatalf("unexpected device response after apply: %+v err=%v", devResp, err)
	}

	rec = do(t, h, http.MethodPost, "/api/devices/"+devID+"/proxy", map[string]string{"action": "clear"}, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("clear proxy: %d %s", rec.Code, rec.Body.String())
	}
	if len(proxyActions) != 3 || proxyActions[1] != "set_proxy" || proxyActions[2] != "clear_proxy" {
		t.Fatalf("unexpected device executor actions: %v", proxyActions)
	}
}
