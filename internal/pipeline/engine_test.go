package pipeline

import (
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

	"farms/internal/config"
	"farms/internal/db"
	"farms/internal/llm"
	"farms/internal/models"
	"farms/internal/orchestrator"
	"farms/internal/recipes"
	"farms/internal/runner"
	"farms/internal/sanity"
	"farms/internal/toolchain"
)

// TestPipelineHelperAdapter acts as mocked yt-dlp, faster-whisper, and ffmpeg-stable-ts subprocesses.
func TestPipelineHelperAdapter(t *testing.T) {
	if os.Getenv("GO_WANT_PIPE_HELPER") != "1" {
		return
	}
	raw, _ := io.ReadAll(os.Stdin)
	var req models.AdapterRequest
	_ = json.Unmarshal(raw, &req)
	_ = os.MkdirAll(req.Workdir, 0o755)
	// Record what the core sent, so regression tests can assert the adapter contract (B2).
	if pb, err := json.Marshal(req.Payload); err == nil && req.Payload["mode"] != "final_check" {
		_ = os.WriteFile(filepath.Join(req.Workdir, "request.json"), pb, 0o644)
	}

	switch req.Stage {
	case models.StageIngestion:
		if len(req.Items) > 0 {
			outPath, _ := req.Items[0].Payload["output_path"].(string)
			_ = os.MkdirAll(filepath.Dir(outPath), 0o755)
			sentence := "Цей підхід дозволяє побудувати стабільну систему без зайвих витрат часу для вашого бренду та отримати кращий результат щодня разом із нашою командою фахівців у будь-який зручний момент для запуску нових роликів."
			tx := `{"language":"uk","segments":[` +
				`{"start_ms":0,"end_ms":30000,"text":"` + sentence + `","no_speech_prob":0.02},` +
				`{"start_ms":30000,"end_ms":60000,"text":"` + sentence + `","no_speech_prob":0.02},` +
				`{"start_ms":60000,"end_ms":90000,"text":"` + sentence + `","no_speech_prob":0.02}]}`
			_ = os.WriteFile(outPath, []byte(tx), 0o644)
			b, _ := json.Marshal(models.AdapterResult{
				Type: "result", OK: true, Items: []models.AdapterItemResult{{ItemID: req.Items[0].ItemID, OK: true}},
			})
			_, _ = os.Stdout.Write(append(b, '\n'))
			os.Exit(0)
		}
		if mode, _ := req.Payload["mode"].(string); mode == "cut_section" {
			clipMP4 := filepath.Join(req.Workdir, "clip.mp4")
			_ = os.WriteFile(clipMP4, []byte("clip-mp4"), 0o644)
			b, _ := json.Marshal(models.AdapterResult{
				Type: "result", OK: true,
				Data: map[string]any{"clip_path": clipMP4},
			})
			_, _ = os.Stdout.Write(append(b, '\n'))
			os.Exit(0)
		}
		if q, _ := req.Payload["query"].(string); q != "" {
			helperTopicScout(req) // footage_scout mock (topic_test.go)
		}
		aud := filepath.Join(req.Workdir, "audio.webm")
		_ = os.WriteFile(aud, []byte("audio-bytes"), 0o644)
		data := map[string]any{"title": "Mock Pod", "duration_sec": 300.0, "width": 1920, "height": 1080, "audio_path": aud}
		if v := os.Getenv("PIPE_HELPER_DUMP"); v != "" { // real yt-dlp audio-first shape: + video-only probe
			probe := filepath.Join(req.Workdir, "probe.mp4")
			_ = os.WriteFile(probe, []byte("video-only-360p"), 0o644)
			_ = json.Unmarshal([]byte(v), &data)
			data["audio_path"], data["probe_path"], data["audio_first"] = aud, probe, true
		}
		b, _ := json.Marshal(models.AdapterResult{Type: "result", OK: true, Data: data})
		_, _ = os.Stdout.Write(append(b, '\n'))
		os.Exit(0)
	case models.StageMutator:
		helperTTS(req) // edge-tts mock (topic_test.go)
	case models.StageRenderer:
		if req.Payload["mode"] == "final_check" {
			helperFinal(req)
		}
		if renderBreaks(req) {
			b, _ := json.Marshal(models.AdapterResult{Type: "result", ErrorCode: models.ErrTransient, ErrorReason: "encoder died"})
			_, _ = os.Stdout.Write(append(b, '\n'))
			os.Exit(0)
		}
		vid := filepath.Join(req.Workdir, "video.mp4")
		cov := filepath.Join(req.Workdir, "cover.jpg")
		_ = os.WriteFile(vid, make([]byte, 600*1024), 0o644)
		_ = os.WriteFile(cov, []byte("jpg"), 0o644)
		helperSubs(req)
		b, _ := json.Marshal(models.AdapterResult{
			Type: "result", OK: true,
			Data: map[string]any{"video_path": vid, "cover_path": cov, "encoder_used": "libx264", "stage": helperStage(req), "mascot": req.Payload["mascot"] != nil,
				"captions": map[string]any{"count": 9, "rows": 1, "room_px": 900, "widest_px": 700}},
		})
		_, _ = os.Stdout.Write(append(b, '\n'))
		os.Exit(0)
	}
}

func setupTestPipelineRoot(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	copyTree := func(rel string) {
		src := filepath.Join("..", "..", rel)
		dst := filepath.Join(root, rel)
		_ = filepath.WalkDir(src, func(p string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			r, _ := filepath.Rel(src, p)
			target := filepath.Join(dst, r)
			_ = os.MkdirAll(filepath.Dir(target), 0o755)
			data, _ := os.ReadFile(p)
			return os.WriteFile(target, data, 0o644)
		})
	}
	copyTree("config")
	for _, name := range piperNames {
		for _, ext := range []string{".onnx", ".onnx.json"} {
			path := filepath.Join(root, "tools", "models", "piper", name+ext)
			if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte("mock"), 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	writeManifest := func(rel, name, stage string, batch bool) {
		p := filepath.Join(root, rel, "adapter.json")
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		m := models.AdapterManifest{
			Name: name, Stage: models.Stage(stage), Runtime: models.RuntimeBinary,
			EntryCommand:  []string{exe, "-test.run=^TestPipelineHelperAdapter$"},
			SchemaVersion: "1.1", MinToolVersion: "1.0.0", TimeoutSec: 30, IdleTimeoutSec: 15, SupportsBatch: batch,
		}
		b, _ := json.Marshal(m)
		_ = os.WriteFile(p, b, 0o644)
	}
	writeManifest("adapters/ingestion/yt_dlp", "yt-dlp", "ingestion", false)
	writeManifest("adapters/ingestion/faster_whisper", "faster-whisper", "ingestion", true)
	writeManifest("adapters/renderer/ffmpeg_stable_ts", "ffmpeg-stable-ts", "renderer", false)
	writeManifest("adapters/ingestion/footage_scout", "footage-scout", "ingestion", false)
	writeManifest("adapters/mutator/tts", "edge-tts", "mutator", false)
	return root
}

func TestQCCommandDeadline(t *testing.T) {
	e := Engine{RunCmd: func(ctx context.Context, _ string, _ ...string) (string, error) {
		deadline, ok := ctx.Deadline()
		if !ok || time.Until(deadline) > 3*time.Minute {
			t.Fatal("missing deadline")
		}
		return "", nil
	}}
	if _, err := e.runCmd(context.Background(), "ffmpeg"); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := e.runCmd(ctx, "ffprobe"); err != context.Canceled {
		t.Fatal(err)
	}
}

func TestEndToEndPhase2DryRunAndOutbox(t *testing.T) {
	t.Setenv("GO_WANT_PIPE_HELPER", "1")
	root := setupTestPipelineRoot(t)

	store, err := db.Open(filepath.Join(root, "data", "factory.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = store.Close() }()
	ctx := context.Background()
	if err := store.MigrateDir(ctx, filepath.Join("..", "..", "migrations")); err != nil {
		t.Fatal(err)
	}

	now := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
	b, _ := store.CreateBrand(ctx, db.Brand{
		ID: "brand_uk", Slug: "uk", Name: "UK Tech", Niche: "tech",
		Language: "uk-UA", MarketCountry: "UA", TargetTimezone: "Europe/Kyiv",
		CTAText: "Лінк у біо", AutoApprove: true,
	}, now)
	_, _ = store.CreateAccount(ctx, db.PlatformAccount{
		ID: "acc_uk_yt", BrandID: b.ID, Platform: "youtube", Handle: "@uktech",
		ExecutionMode: "manual_outbox", CTAMode: "bio_link",
	}, now)
	_, _, _ = store.AddOrGetSource(ctx, "https://www.youtube.com/watch?v=dQw4w9WgXcQ", now)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Messages []struct{ Content string } `json:"messages"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		w.WriteHeader(http.StatusOK)
		if len(req.Messages) > 0 && strings.Contains(req.Messages[0].Content, "hook_score") {
			_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"{\"clips\":[{\"start_ms\":0,\"end_ms\":30000,\"hook_score\":0.9,\"hook_type\":\"bold\",\"summary\":\"Огляд системи\"}]}"}}]}`))
			return
		}
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"{\"hook_text\":\"Як побудувати систему без зайвих витрат\",\"caption_text\":\"Цей підхід дозволяє побудувати стабільну систему для вашого бренду щодня.\",\"hashtags\":[\"#система\"]}"}}]}`))
	}))
	defer srv.Close()

	cfg := config.Config{
		HardwareDevice: "cpu", LLMProvider: "openai", LLMBaseURL: srv.URL + "/v1",
		LLMAPIKey: "sk-test-1234", LLMModel: "gemini-2.5-flash",
		IngestMaxHeight: 1080, IngestMaxSourceMinutes: 45, FFMPEGEncoder: "auto",
		JitterMinMinutes: -15, JitterMaxMinutes: 25,
	}
	gate, _ := sanity.LoadDir(filepath.Join(root, "config"))
	cat, _ := recipes.LoadDir(filepath.Join(root, "config", "recipes"))
	cache := llm.NewCache(filepath.Join(root, "data", "cache"))

	eng := &Engine{
		Root: root, Config: cfg, Store: store,
		Runner: runner.New(orchestrator.NewPools(1, 2, 2), nil, nil, nil),
		LLM:    llm.NewClient(cfg, cache, nil), Cache: cache, Sanity: gate, Recipes: cat,
		Layout: toolchain.Resolve(root), Hardware: toolchain.HardwareProfile{EffectiveDevice: "cpu", VideoEncoder: "libx264"},
		Now: func() time.Time { return now },
		RunCmd: func(_ context.Context, name string, _ ...string) (string, error) {
			if name == "ffprobe" {
				return `{"streams":[{"codec_type":"video","width":1080,"height":1920,"duration":"30.0"},{"codec_type":"audio","duration":"30.0"}],"format":{"duration":"30.0"}}`, nil
			}
			return "[Parsed_volumedetect_0] max_volume: -14.0 dB\nI: -17.2 LUFS\n", nil
		},
	}

	drySum, err := eng.RunOnce(ctx, "boot-1", true)
	if err != nil || !drySum.DryRun || drySum.SourcesProcessed != 1 {
		t.Fatalf("dryRun unexpected: sum=%+v err=%v", drySum, err)
	}

	sum, err := eng.RunOnce(ctx, "boot-1", false)
	if err != nil || sum.SourcesProcessed != 1 || sum.ClipsReady != 1 || sum.VariantsRendered != 1 || sum.PublicationsExported != 1 {
		rep, _ := store.GetStatusReport(ctx, "")
		t.Fatalf("live RunOnce unexpected: sum=%+v err=%v problems=%+v counts=%+v", sum, err, rep.Problems, rep.Counts)
	}

	pubs, _ := store.ListOutboxPublications(ctx, "EXPORTED")
	if len(pubs) != 1 {
		t.Fatalf("expected 1 EXPORTED publication, got %+v", pubs)
	}
	if err := store.ConfirmPublication(ctx, pubs[0].ID, "https://youtube.com/shorts/abc12345678", now); err != nil {
		t.Fatalf("ConfirmPublication failed: %v", err)
	}
}
