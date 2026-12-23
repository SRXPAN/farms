package pipeline

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"farms/internal/config"
	"farms/internal/db"
	"farms/internal/llm"
	"farms/internal/orchestrator"
	"farms/internal/outbox"
	"farms/internal/recipes"
	"farms/internal/runner"
	"farms/internal/sanity"
	"farms/internal/toolchain"
)

var regressNow = time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC) // 12:00 in Europe/Kyiv

func openRegressStore(t *testing.T, root string) *db.Store {
	t.Helper()
	store, err := db.Open(filepath.Join(root, "data", "factory.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	if err := store.MigrateDir(context.Background(), filepath.Join("..", "..", "migrations")); err != nil {
		t.Fatal(err)
	}
	return store
}

func seedBrand(t *testing.T, store *db.Store, id, lang string) {
	t.Helper()
	ctx := context.Background()
	if _, err := store.CreateBrand(ctx, db.Brand{
		ID: id, Slug: id, Name: id, Niche: "tech", Language: lang, MarketCountry: "UA",
		TargetTimezone: "Europe/Kyiv", CTAText: "Лінк у біо", AutoApprove: true,
	}, regressNow); err != nil {
		t.Fatal(err)
	}
	if _, err := store.CreateAccount(ctx, db.PlatformAccount{
		ID: "acc_" + id, BrandID: id, Platform: "youtube", Handle: "@" + id,
		ExecutionMode: "manual_outbox", CTAMode: "bio_link", MaxPostsPerDay: 10,
	}, regressNow); err != nil {
		t.Fatal(err)
	}
}

// seedReadyVariant creates source -> clip -> READY variant with a rendered video at videoPath.
func seedReadyVariant(t *testing.T, store *db.Store, sourceURL, brandID, videoPath string, createdAt time.Time) string {
	t.Helper()
	ctx := context.Background()
	src, _, err := store.AddOrGetSource(ctx, sourceURL, regressNow)
	if err != nil {
		t.Fatal(err)
	}
	clip, _, err := store.CreateOrGetClip(ctx, db.SourceClip{SourceID: src.ID, StartMs: 0, EndMs: 30000, RecipeID: "long_talking_basic"}, regressNow)
	if err != nil {
		t.Fatal(err)
	}
	v, _, err := store.CreateOrGetVariant(ctx, db.Variant{ClipID: clip.ID, BrandID: brandID, RecipeID: "long_talking_basic", Language: "uk-UA"}, regressNow)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Writer().ExecContext(ctx,
		`UPDATE variants SET status='READY', qc_status='PASSED', video_path=?, duration_sec=30, created_at=?, script_json=? WHERE id=?`,
		videoPath, db.FormatTime(createdAt), `{"caption_text":"Підпис"}`, v.ID); err != nil {
		t.Fatal(err)
	}
	return v.ID
}

func writeVideo(t *testing.T, path string) string {
	t.Helper()
	_ = os.MkdirAll(filepath.Dir(path), 0o755)
	if err := os.WriteFile(path, make([]byte, 1024), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func scheduledLocalDates(t *testing.T, store *db.Store) map[string]string {
	t.Helper()
	rows, err := store.Reader().Query(`SELECT variant_id, scheduled_at FROM publications`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	kyiv, _ := time.LoadLocation("Europe/Kyiv")
	out := map[string]string{}
	for rows.Next() {
		var vid, at string
		_ = rows.Scan(&vid, &at)
		ts, _ := db.ParseTime(at)
		out[vid] = ts.In(kyiv).Format("2006-01-02")
	}
	return out
}

// Regression (audit B3): the Drip-Feed offset is the variant's order inside its own donor, so
// 3 donors x 2 brands all land on day 0 instead of being pushed to day 1 and 2 by a global index.
func TestDripFeedOffsetIsPerSource(t *testing.T) {
	root := t.TempDir()
	store := openRegressStore(t, root)
	seedBrand(t, store, "brand_a", "uk-UA")
	seedBrand(t, store, "brand_b", "uk-UA")
	for i := range 3 {
		url := fmt.Sprintf("https://www.youtube.com/watch?v=donor%07d", i)
		for j, brand := range []string{"brand_a", "brand_b"} {
			vid := writeVideo(t, filepath.Join(root, "temp", fmt.Sprintf("s%d_%d", i, j), "video.mp4"))
			seedReadyVariant(t, store, url, brand, vid, regressNow.Add(time.Duration(i*2+j)*time.Minute))
		}
	}
	eng := &Engine{Root: root, Store: store, Now: func() time.Time { return regressNow },
		Config: config.Config{JitterMinMinutes: -15, JitterMaxMinutes: 25}}

	var sum RunSummary
	if err := eng.scheduleAndExportReady(context.Background(), &sum); err != nil {
		t.Fatalf("scheduleAndExportReady: %v", err)
	}
	dates := scheduledLocalDates(t, store)
	if len(dates) != 6 {
		t.Fatalf("expected 6 publications, got %d: %v", len(dates), dates)
	}
	for vid, d := range dates {
		if d != "2026-12-09" {
			t.Errorf("variant %s scheduled on %s, want day 0 (2026-12-09): offset must not grow with global READY count", vid, d)
		}
	}
	// A second pass must not recompute slots for variants that are already queued.
	if err := eng.scheduleAndExportReady(context.Background(), &sum); err != nil || len(scheduledLocalDates(t, store)) != 6 {
		t.Fatalf("second pass must be idempotent: err=%v", err)
	}
}

func TestVariantRankInSourceSkipsFailed(t *testing.T) {
	list := []db.Variant{{ID: "a", Status: "READY"}, {ID: "b", Status: "FAILED"}, {ID: "c", Status: "READY"}, {ID: "d", Status: "PENDING"}}
	for id, want := range map[string]int{"a": 0, "c": 1, "d": 2, "zz": -1} {
		if got := variantRankInSource(list, id); got != want {
			t.Errorf("rank(%s)=%d want %d", id, got, want)
		}
	}
}

// Regression (audit B4): a broken package (missing video) is moved to FAILED and the rest of the
// queue is still exported; the run itself does not fail.
func TestExportIsolatesBrokenPackage(t *testing.T) {
	root := t.TempDir()
	store := openRegressStore(t, root)
	seedBrand(t, store, "brand_a", "uk-UA")
	good := writeVideo(t, filepath.Join(root, "temp", "good", "video.mp4"))
	goodID := seedReadyVariant(t, store, "https://www.youtube.com/watch?v=goodgood001", "brand_a", good, regressNow)
	badID := seedReadyVariant(t, store, "https://www.youtube.com/watch?v=badbadbad01", "brand_a",
		filepath.Join(root, "temp", "gone", "video.mp4"), regressNow.Add(time.Minute))

	eng := &Engine{Root: root, Store: store, Now: func() time.Time { return regressNow }}
	var sum RunSummary
	if err := eng.scheduleAndExportReady(context.Background(), &sum); err != nil {
		t.Fatalf("one broken package must not abort the run: %v", err)
	}
	if sum.PublicationsExported != 1 || sum.PublicationsFailed != 1 {
		t.Fatalf("want exported=1 failed=1, got %+v", sum)
	}
	status := map[string]string{}
	pubs, _ := store.ListOutboxPublications(context.Background(), "")
	for _, p := range pubs {
		status[p.VariantID] = p.Status
	}
	if status[goodID] != "EXPORTED" || status[badID] != "FAILED" {
		t.Fatalf("unexpected statuses: %v", status)
	}
	// CLI/UI entry point must behave the same way.
	res, err := outbox.ExportDue(context.Background(), store, root, false, nil, nil)
	if err != nil || res.Failed != 0 {
		t.Fatalf("nothing left to export: res=%+v err=%v", res, err)
	}
}

func TestClipBoundsNeverExceedValidatorCap(t *testing.T) {
	eng := &Engine{}
	b := eng.clipBoundsFor(recipes.Recipe{ClipMinDurationSec: 20, ClipMaxDurationSec: 90})
	if b.MaxSec != 60 || b.PromptMinSec != 20 || b.AcceptMinSec != 15 {
		t.Fatalf("unexpected bounds %+v", b)
	}
	for _, tc := range []struct {
		start, end int64
		ok         bool
	}{{0, 60000, true}, {0, 60001, false}, {0, 65000, false}, {0, 14000, false}, {30000, 50000, true}} {
		err := validateExtractedClips(extractClipsResult{Clips: []extractedClipSpec{{StartMs: tc.start, EndMs: tc.end}}}, b)
		if (err == nil) != tc.ok {
			t.Errorf("clip [%d..%d] ok=%v err=%v", tc.start, tc.end, tc.ok, err)
		}
	}
}

// Regression (audit B2 + language filter + passport): for an audio-first donor the clip is cut
// with pad_ms, the renderer gets input_offset_ms=start-pad, meta.json reports the ffprobe length,
// only same-language brands get variants, and triage_json keeps the detected language.
func TestAudioFirstClipWindowLanguageFilterAndPassport(t *testing.T) {
	t.Setenv("GO_WANT_PIPE_HELPER", "1")
	root := setupTestPipelineRoot(t)
	store := openRegressStore(t, root)
	ctx := context.Background()
	seedBrand(t, store, "brand_uk", "uk-UA")
	seedBrand(t, store, "brand_en", "en-US")
	src, _, _ := store.AddOrGetSource(ctx, "https://www.youtube.com/watch?v=dQw4w9WgXcQ", regressNow)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Messages []struct{ Content string } `json:"messages"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		if len(req.Messages) > 0 && strings.Contains(req.Messages[0].Content, "hook_score") {
			_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"{\"clips\":[{\"start_ms\":30000,\"end_ms\":60000,\"hook_score\":0.9,\"hook_type\":\"bold\",\"summary\":\"x\"}]}"}}]}`))
			return
		}
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"{\"hook_text\":\"Як побудувати систему без зайвих витрат\",\"caption_text\":\"Цей підхід дозволяє побудувати стабільну систему для вашого бренду щодня.\",\"hashtags\":[]}"}}]}`))
	}))
	defer srv.Close()

	cfg := config.Config{HardwareDevice: "cpu", LLMProvider: "openai", LLMBaseURL: srv.URL + "/v1", LLMAPIKey: "sk-test-1234",
		LLMModel: "m", IngestMaxHeight: 1080, IngestMaxSourceMinutes: 45, FFMPEGEncoder: "auto", JitterMinMinutes: -15, JitterMaxMinutes: 25}
	gate, _ := sanity.LoadDir(filepath.Join(root, "config"))
	cat, _ := recipes.LoadDir(filepath.Join(root, "config", "recipes"))
	cache := llm.NewCache(filepath.Join(root, "data", "cache"))
	eng := &Engine{Root: root, Config: cfg, Store: store, Runner: runner.New(orchestrator.NewPools(1, 2, 2), nil, nil, nil),
		LLM: llm.NewClient(cfg, cache, nil), Cache: cache, Sanity: gate, Recipes: cat, Layout: toolchain.Resolve(root),
		Hardware: toolchain.HardwareProfile{EffectiveDevice: "cpu", VideoEncoder: "libx264"}, Now: func() time.Time { return regressNow },
		RunCmd: func(_ context.Context, name string, _ ...string) (string, error) {
			if name == "ffprobe" {
				return `{"streams":[{"codec_type":"video","width":1080,"height":1920,"duration":"29.97"},{"codec_type":"audio","duration":"29.97"}],"format":{"duration":"29.97"}}`, nil
			}
			return "[Parsed_volumedetect_0] max_volume: -14.0 dB\nI: -17.2 LUFS\n", nil
		}}

	sum, err := eng.RunOnce(ctx, "boot-1", false)
	if err != nil || sum.PublicationsExported != 1 {
		t.Fatalf("RunOnce: sum=%+v err=%v", sum, err)
	}
	if !strings.Contains(strings.Join(sum.Warnings, "\n"), "brand_en") {
		t.Errorf("expected a warning about the skipped en-US brand, got %v", sum.Warnings)
	}
	vars, _ := store.ListVariantsBySource(ctx, src.ID)
	if len(vars) != 1 || vars[0].BrandID != "brand_uk" {
		t.Fatalf("only the uk brand may get a variant from a uk donor, got %+v", vars)
	}
	if vars[0].DurationSec == nil || *vars[0].DurationSec != 29.97 {
		t.Errorf("duration must come from ffprobe of the rendered file, got %v", vars[0].DurationSec)
	}
	clips, _ := store.ListClipsBySource(ctx, src.ID)
	cutReq := readRequest(t, filepath.Join(root, "temp", src.ID, clips[0].ID, "request.json"))
	renderReq := readRequest(t, filepath.Join(root, "temp", src.ID, vars[0].ID, "request.json"))
	if cutReq["pad_ms"] != float64(1000) {
		t.Errorf("cut_section must receive pad_ms=1000, got %v", cutReq["pad_ms"])
	}
	want := map[string]float64{"start_ms": 30000, "end_ms": 60000, "input_offset_ms": 29000, "clip_offset_ms": 30000, "duration_sec": 30}
	for k, v := range want {
		if renderReq[k] != v {
			t.Errorf("render payload %s=%v, want %v", k, renderReq[k], v)
		}
	}
	srcRow, _ := store.GetSource(ctx, src.ID)
	if !strings.Contains(srcRow.TriageJSON, `"language":"uk"`) || !strings.Contains(srcRow.TriageJSON, "words_per_min") {
		t.Errorf("triage_json must keep detected language and speech density: %s", srcRow.TriageJSON)
	}
	pubs, _ := store.ListOutboxPublications(ctx, "EXPORTED")
	pkg, _, _, _ := outbox.PackageDir(root, pubs[0])
	meta := readRequest(t, filepath.Join(pkg, "meta.json"))
	if meta["duration_sec"] != 29.97 {
		t.Errorf("meta.json duration_sec=%v, want 29.97", meta["duration_sec"])
	}
}

func readRequest(t *testing.T, path string) map[string]any {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

// Regression: with the CLI default --root "." every path sent to adapters must be absolute,
// because adapters run with cwd = adapters/<stage>/<name>/.
func TestBuildEngineResolvesRelativeRoot(t *testing.T) {
	root := setupTestPipelineRoot(t)
	store := openRegressStore(t, root)
	prev, _ := os.Getwd()
	if err := os.Chdir(root); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chdir(prev) }()

	eng, _, err := BuildEngine(context.Background(), ".", config.Config{HardwareDevice: "cpu"}, store, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !filepath.IsAbs(eng.Root) || !filepath.IsAbs(eng.Cache.RootDir) {
		t.Fatalf("engine root/cache must be absolute, got %q / %q", eng.Root, eng.Cache.RootDir)
	}
}
