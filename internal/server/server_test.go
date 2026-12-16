package server

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"farms/internal/db"
)

func newTestServer(t *testing.T) (*Server, *db.Store, string) {
	t.Setenv("TELEGRAM_BOT_TOKEN", "")
	t.Setenv("TELEGRAM_CHAT_ID", "")
	t.Helper()
	root := t.TempDir()
	store, err := db.Open(filepath.Join(root, "data", "factory.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	if err := store.MigrateDir(context.Background(), filepath.Join("..", "..", "migrations")); err != nil {
		t.Fatal(err)
	}
	env := filepath.Join(root, ".env")
	_ = os.WriteFile(env, []byte("LLM_PROVIDER=lmstudio\nLLM_MODEL=qwen\nHARDWARE_DEVICE=cpu\n"), 0o600)
	srv, err := New(Options{Root: root, EnvPath: env, Store: store, LockPath: filepath.Join(root, "data", "factory.lock"), Version: "test"})
	if err != nil {
		t.Fatal(err)
	}
	return srv, store, root
}

func do(t *testing.T, h http.Handler, method, path string, body any, mutate func(*http.Request)) *httptest.ResponseRecorder {
	t.Helper()
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req := httptest.NewRequest(method, path, rd)
	req.Host = "127.0.0.1:8080"
	if method != http.MethodGet {
		req.Header.Set("X-Factory-UI", "1")
	}
	if mutate != nil {
		mutate(req)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestGuardBlocksRebindingAndCrossSiteRequests(t *testing.T) {
	srv, _, _ := newTestServer(t)
	h := srv.Handler()
	if rec := do(t, h, "GET", "/api/brands", nil, func(r *http.Request) { r.Host = "evil.example:8080" }); rec.Code != 403 {
		t.Errorf("non-loopback Host must be rejected, got %d", rec.Code)
	}
	if rec := do(t, h, "POST", "/api/sources", map[string]string{"url": "https://youtu.be/x"}, func(r *http.Request) { r.Header.Del("X-Factory-UI") }); rec.Code != 403 {
		t.Errorf("mutation without X-Factory-UI must be rejected, got %d", rec.Code)
	}
	if rec := do(t, h, "POST", "/api/sources", map[string]string{"url": "https://youtu.be/x"}, func(r *http.Request) { r.Header.Set("Origin", "https://evil.example") }); rec.Code != 403 {
		t.Errorf("cross-origin mutation must be rejected, got %d", rec.Code)
	}
	for addr, ok := range map[string]bool{"127.0.0.1:8080": true, "localhost:9000": true, "[::1]:8080": true, "0.0.0.0:8080": false, "192.168.1.5:8080": false} {
		if err := ValidateLoopbackAddr(addr); (err == nil) != ok {
			t.Errorf("ValidateLoopbackAddr(%s) err=%v, want ok=%v", addr, err, ok)
		}
	}
}

func TestStaticAssetsHaveExplicitTypes(t *testing.T) {
	srv, _, _ := newTestServer(t)
	h := srv.Handler()

	assets := map[string]string{
		"/":                      "text/html",
		"/mark.svg":              "image/svg+xml",
		"/style.css":             "text/css",
		"/styles/tokens.css":     "text/css",
		"/styles/layout.css":     "text/css",
		"/styles/components.css": "text/css",
		"/styles/forms.css":      "text/css",
		"/styles/dashboard.css":  "text/css",
		"/styles/studio.css":     "text/css",
		"/styles/library.css":    "text/css",
		"/styles/analytics.css":  "text/css",
		"/styles/system.css":     "text/css",
		"/theme.js":              "text/javascript",
		"/app.js":                "text/javascript",
		"/icons.js":              "text/javascript",
		"/i18n_labels.js":        "text/javascript",
		"/controls.js":           "text/javascript",
		"/forms.js":              "text/javascript",
		"/activity.js":           "text/javascript",
		"/dashboard.js":          "text/javascript",
		"/outbox.js":             "text/javascript",
		"/studio.js":             "text/javascript",
		"/delivery.js":           "text/javascript",
		"/editor.js":             "text/javascript",
		"/calendar.js":           "text/javascript",
		"/pipeline.js":           "text/javascript",
		"/topics.js":             "text/javascript",
		"/feeds.js":              "text/javascript",
		"/registry.js":           "text/javascript",
		"/policy.js":             "text/javascript",
		"/publisher.js":          "text/javascript",
		"/analytics.js":          "text/javascript",
		"/charts.js":             "text/javascript",
		"/economics.js":          "text/javascript",
		"/system.js":             "text/javascript",
		"/devices.js":            "text/javascript",
	}
	for path, ctype := range assets {
		rec := do(t, h, "GET", path, nil, nil)
		if rec.Code != 200 || !strings.HasPrefix(rec.Header().Get("Content-Type"), ctype) {
			t.Errorf("%s: code=%d type=%q (want %q)", path, rec.Code, rec.Header().Get("Content-Type"), ctype)
		}
		if got := rec.Header().Get("X-Content-Type-Options"); got != "nosniff" {
			t.Errorf("%s: X-Content-Type-Options=%q, want nosniff", path, got)
		}
		if got := rec.Header().Get("Cache-Control"); got != "no-store" {
			t.Errorf("%s: Cache-Control=%q, want no-store", path, got)
		}
		csp := rec.Header().Get("Content-Security-Policy")
		for _, directive := range []string{
			"default-src 'self'",
			"img-src 'self' data:",
			"media-src 'self' blob:",
			"style-src 'self'",
			"script-src 'self'",
			"connect-src 'self'",
			"frame-ancestors 'none'",
		} {
			if !strings.Contains(csp, directive) {
				t.Errorf("%s: CSP %q missing %q", path, csp, directive)
			}
		}
	}

	body := do(t, h, "GET", "/", nil, nil).Body.String()
	if !strings.Contains(body, "Farm Workbench") {
		t.Error("index.html not embedded")
	}
	for _, required := range []string{`id="sidebar"`, `id="theme"`, `href="/mark.svg"`} {
		if !strings.Contains(body, required) {
			t.Errorf("index.html missing %s", required)
		}
	}
	for _, tab := range []string{"dashboard", "outbox", "topics", "registry", "analytics", "system"} {
		if !strings.Contains(body, `data-tab="`+tab+`"`) || !strings.Contains(body, `id="tab-`+tab+`"`) {
			t.Errorf("Workbench must expose the %q section", tab)
		}
	}
	for _, legacy := range []string{`data-tab="pipeline"`, `id="tab-pipeline"`, `data-tab="devices"`, `id="tab-devices"`} {
		if strings.Contains(body, legacy) {
			t.Errorf("Workbench should fold %s into the 6-section IA", legacy)
		}
	}
	for _, forbidden := range []string{"<script>", "<style", "onclick="} {
		if strings.Contains(body, forbidden) {
			t.Errorf("index.html violates CSP with inline %q", forbidden)
		}
	}
}

func TestRegistrySourceAndConfirmFlow(t *testing.T) {
	srv, store, _ := newTestServer(t)
	h := srv.Handler()
	rec := do(t, h, "POST", "/api/brands", map[string]any{"slug": "brand_one", "name": "Brand One", "niche": "tech",
		"language": "en-US", "market_country": "US", "target_timezone": "America/New_York", "auto_approve": true}, nil)
	if rec.Code != 201 {
		t.Fatalf("create brand: %d %s", rec.Code, rec.Body)
	}
	var brand db.Brand
	_ = json.Unmarshal(rec.Body.Bytes(), &brand)
	if rec := do(t, h, "POST", "/api/accounts", map[string]any{"brand_id": brand.ID, "platform": "youtube", "handle": "@one"}, nil); rec.Code != 201 {
		t.Fatalf("create account: %d %s", rec.Code, rec.Body)
	}
	if rec := do(t, h, "POST", "/api/sources", map[string]string{"url": "https://www.youtube.com/watch?v=dQw4w9WgXcQ"}, nil); rec.Code != 200 {
		t.Fatalf("add source: %d %s", rec.Code, rec.Body)
	}
	for _, p := range []string{"/api/brands", "/api/accounts", "/api/sources", "/api/clips", "/api/variants", "/api/publications", "/api/status", "/api/info", "/api/run"} {
		if rec := do(t, h, "GET", p, nil, nil); rec.Code != 200 {
			t.Errorf("GET %s: %d %s", p, rec.Code, rec.Body)
		}
	}
	if rec := do(t, h, "GET", "/api/clips", nil, nil); strings.TrimSpace(rec.Body.String()) != "[]" {
		t.Errorf("empty lists must be [] not null, got %s", rec.Body)
	}
	if rec := do(t, h, "POST", "/api/publications/pub_missing/confirm", map[string]string{"url": "not-a-url"}, nil); rec.Code != 400 {
		t.Errorf("confirm must validate URL, got %d", rec.Code)
	}
	srcs, _ := store.ListSources(context.Background())
	if len(srcs) != 1 {
		t.Fatalf("source not stored: %+v", srcs)
	}
}

func seedVariantWithVideo(t *testing.T, store *db.Store, videoPath string) string {
	t.Helper()
	ctx := context.Background()
	now := time.Now()
	b, err := store.CreateBrand(ctx, db.Brand{Slug: "b", Name: "B", Niche: "n", Language: "en-US", MarketCountry: "US", TargetTimezone: "UTC"}, now)
	if err != nil {
		t.Fatal(err)
	}
	src, _, _ := store.AddOrGetSource(ctx, "https://www.youtube.com/watch?v=mediamedia1", now)
	clip, _, _ := store.CreateOrGetClip(ctx, db.SourceClip{SourceID: src.ID, StartMs: 0, EndMs: 20000, RecipeID: "r"}, now)
	v, _, err := store.CreateOrGetVariant(ctx, db.Variant{ClipID: clip.ID, BrandID: b.ID, RecipeID: "r", Language: "en-US"}, now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Writer().Exec(`UPDATE variants SET status='REVIEW_BUFFER', video_path=? WHERE id=?`, videoPath, v.ID); err != nil {
		t.Fatal(err)
	}
	return v.ID
}

func TestMediaIsServedByIDOnlyInsideProject(t *testing.T) {
	srv, store, root := newTestServer(t)
	h := srv.Handler()
	vid := filepath.Join(root, "temp", "src", "var", "video.mp4")
	_ = os.MkdirAll(filepath.Dir(vid), 0o755)
	_ = os.WriteFile(vid, []byte("0123456789"), 0o644)
	_ = os.WriteFile(filepath.Join(filepath.Dir(vid), "subs.ass"), []byte("Dialogue: 0,0:00:00.50,0:00:01.50,Default,,0,0,0,,Hi"), 0o644)
	id := seedVariantWithVideo(t, store, vid)

	rec := do(t, h, "GET", "/media/variant/"+id+"/video", nil, func(r *http.Request) { r.Header.Set("Range", "bytes=2-5") })
	if rec.Code != http.StatusPartialContent || rec.Body.String() != "2345" || rec.Header().Get("Content-Type") != "video/mp4" {
		t.Fatalf("range request: code=%d body=%q type=%q", rec.Code, rec.Body, rec.Header().Get("Content-Type"))
	}
	if rec := do(t, h, "GET", "/media/variant/"+id+"/subs", nil, nil); rec.Code != 200 || !strings.Contains(rec.Body.String(), "Dialogue") {
		t.Errorf("subs: %d", rec.Code)
	}
	if rec := do(t, h, "GET", "/media/variant/..%2F..%2Fetc/video", nil, nil); rec.Code == 200 {
		t.Error("path-like ids must never be served")
	}

	outside := filepath.Join(t.TempDir(), "secret.mp4")
	_ = os.WriteFile(outside, []byte("secret"), 0o644)
	_, _ = store.Writer().Exec(`UPDATE variants SET video_path=? WHERE id=?`, outside, id)
	if rec := do(t, h, "GET", "/media/variant/"+id+"/video", nil, nil); rec.Code != 403 {
		t.Errorf("file outside the project must be forbidden, got %d", rec.Code)
	}

	if rec := do(t, h, "POST", "/api/variants/"+id+"/approve", nil, nil); rec.Code != 200 {
		t.Errorf("approve: %d %s", rec.Code, rec.Body)
	}
}

func TestEventStreamSendsRunState(t *testing.T) {
	srv, _, _ := newTestServer(t)
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", ts.URL+"/api/events/stream", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream") {
		t.Fatalf("content-type %q", resp.Header.Get("Content-Type"))
	}
	sc := bufio.NewScanner(resp.Body)
	for sc.Scan() {
		if sc.Text() == "event: run" {
			return
		}
	}
	t.Fatal("no run event received")
}

func TestLLMTestTargetAndHybridInfo(t *testing.T) {
	srv, _, root := newTestServer(t)
	h := srv.Handler()
	if rec := do(t, h, "POST", "/api/llm/test", map[string]string{"target": "mars"}, nil); rec.Code != 400 {
		t.Errorf("unknown target must be rejected, got %d", rec.Code)
	}
	env := "LLM_PROVIDER=gemini\nLLM_API_KEY=AIza\nLLM_MODEL=gemini-2.5-flash\nLLM_ROUTING_MODE=hybrid\n" +
		"LOCAL_LLM_BASE_URL=http://127.0.0.1:1234/v1\nLOCAL_LLM_MODEL=qwen/qwen3.5-9b\nHARDWARE_DEVICE=cpu\n"
	_ = os.WriteFile(filepath.Join(root, ".env"), []byte(env), 0o600)
	var info map[string]any
	_ = json.Unmarshal(do(t, h, "GET", "/api/info", nil, nil).Body.Bytes(), &info)
	if info["llm_routing_mode"] != "hybrid" || info["local_llm_model"] != "qwen/qwen3.5-9b" {
		t.Errorf("info must expose the hybrid routing: %v", info)
	}
	if strings.Contains(do(t, h, "GET", "/api/info", nil, nil).Body.String(), "AIza") {
		t.Error("API key must never be exposed by /api/info")
	}
}

func TestTopicsAPIAndShotMedia(t *testing.T) {
	srv, store, root := newTestServer(t)
	h := srv.Handler()
	rec := do(t, h, "POST", "/api/brands", map[string]any{"slug": "games", "name": "Games", "niche": "gaming",
		"language": "en-US", "market_country": "US", "target_timezone": "UTC"}, nil)
	var brand db.Brand
	_ = json.Unmarshal(rec.Body.Bytes(), &brand)
	rec = do(t, h, "POST", "/api/topics", map[string]any{"brand_id": brand.ID, "query": "GTA 6", "modifiers": []string{"official trailer"}}, nil)
	if rec.Code != 201 {
		t.Fatalf("create topic: %d %s", rec.Code, rec.Body)
	}
	var topic db.Topic
	_ = json.Unmarshal(rec.Body.Bytes(), &topic)
	shotPath := filepath.Join(root, "data", "assets", "topics", topic.ID, "shots", "a.mp4")
	_ = os.MkdirAll(filepath.Dir(shotPath), 0o755)
	_ = os.WriteFile(shotPath, []byte("0123456789"), 0o644)
	ins, _ := store.InsertTopicShots(context.Background(), topic.ID, []db.TopicShot{{FilePath: shotPath, ThumbPath: shotPath, DurationMs: 3000}}, time.Now())
	id := ins[0].ID

	if rec := do(t, h, "GET", "/api/topics", nil, nil); rec.Code != 200 || !strings.Contains(rec.Body.String(), "official trailer") {
		t.Errorf("list topics: %d %s", rec.Code, rec.Body)
	}
	if rec := do(t, h, "GET", "/media/shot/"+id+"/video", nil, func(r *http.Request) { r.Header.Set("Range", "bytes=0-3") }); rec.Code != 206 || rec.Body.String() != "0123" {
		t.Errorf("shot media must stream by ID with Range: %d %q", rec.Code, rec.Body)
	}
	if rec := do(t, h, "POST", "/api/shots/"+id+"/mark", map[string]bool{"clean": false}, nil); rec.Code != 200 {
		t.Errorf("mark bad: %d %s", rec.Code, rec.Body)
	}
	if sh, _ := store.GetTopicShot(context.Background(), id); !sh.Manual || sh.IsClean == nil || *sh.IsClean {
		t.Errorf("manual bad verdict not stored: %+v", sh)
	}
	if rec := do(t, h, "DELETE", "/api/shots/"+id, nil, nil); rec.Code != 200 {
		t.Errorf("delete shot: %d", rec.Code)
	}
	if _, err := os.Stat(shotPath); !os.IsNotExist(err) {
		t.Error("deleting a shot must remove its file")
	}
	if rec := do(t, h, "POST", "/api/topics/"+topic.ID+"/generate", map[string]int{"count": 1}, nil); rec.Code != 400 {
		t.Errorf("generate must validate .env before starting a background job (test .env lacks DISK_MIN_FREE_GB etc.): %d %s", rec.Code, rec.Body)
	}
}
