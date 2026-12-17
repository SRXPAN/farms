package pipeline

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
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

// TestScoutHashHelper mocks footage_scout for scout_hash_test.go without modifying shared helpers.
func TestScoutHashHelper(t *testing.T) {
	if os.Getenv("GO_WANT_SCOUT_HASH_HELPER") != "1" {
		return
	}
	raw, _ := io.ReadAll(os.Stdin)
	var req models.AdapterRequest
	_ = json.Unmarshal(raw, &req)
	_ = os.MkdirAll(req.Workdir, 0o755)
	if pb, err := json.Marshal(req.Payload); err == nil {
		_ = os.WriteFile(filepath.Join(req.Workdir, "request.json"), pb, 0o644)
	}
	dir, _ := req.Payload["shots_dir"].(string)
	start := int(req.Payload["start_n"].(float64))
	_ = os.MkdirAll(filepath.Join(dir, "thumbs"), 0o755)

	writeShotFiles := func(name string) (string, string) {
		mp4 := filepath.Join(dir, name+".mp4")
		thumb := filepath.Join(dir, "thumbs", name+".jpg")
		_ = os.WriteFile(mp4, []byte("mp4"), 0o644)
		_ = os.WriteFile(thumb, []byte("mid"), 0o644)
		_ = os.WriteFile(filepath.Join(dir, "thumbs", name+".first.jpg"), []byte("first"), 0o644)
		_ = os.WriteFile(filepath.Join(dir, "thumbs", name+".last.jpg"), []byte("last"), 0o644)
		return mp4, thumb
	}

	var shots []map[string]any
	if os.Getenv("SCOUT_HASH_ALL_DUPS") == "1" {
		mp4, thumb := writeShotFiles("dup_only")
		shots = append(shots, map[string]any{
			"n": start, "file_path": mp4, "thumb_path": thumb, "duration_ms": 3000,
			"source_url": "https://youtu.be/dup", "source_title": "Dup",
			"dhash": "aaaaaaaaaaaaaaaa", "phash": "bbbbbbbbbbbbbbbb",
		})
	} else {
		mp4Dup, thumbDup := writeShotFiles("raced_dup")
		mp4Keep, thumbKeep := writeShotFiles("unique_shot")
		shots = append(shots,
			map[string]any{
				"n": start, "file_path": mp4Dup, "thumb_path": thumbDup, "duration_ms": 3000,
				"source_url": "https://youtu.be/v1", "source_title": "V1",
				"dhash": "aaaaaaaaaaaaaaaa", "phash": "bbbbbbbbbbbbbbbb",
			},
			map[string]any{
				"n": start + 1, "file_path": mp4Keep, "thumb_path": thumbKeep, "duration_ms": 3000,
				"source_url": "https://youtu.be/v1", "source_title": "V1",
				"dhash": "0000000000000000", "phash": "1111111111111111",
			},
		)
	}
	sheet := filepath.Join(filepath.Dir(dir), "sheets", "sheet_0001.jpg")
	_ = os.MkdirAll(filepath.Dir(sheet), 0o755)
	_ = os.WriteFile(sheet, []byte("sheet"), 0o644)
	writeResult(map[string]any{
		"videos": []any{map[string]any{"id": "v1", "url": "https://youtu.be/v1"}},
		"shots":  shots,
		"sheets": []any{map[string]any{"paths": []string{sheet, sheet, sheet}, "first_n": start, "count": len(shots)}},
	})
}

func setupScoutHashManifest(t *testing.T, root string) {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(root, "adapters", "ingestion", "footage_scout", "adapter.json")
	m := models.AdapterManifest{
		Name: "footage-scout", Stage: models.StageIngestion, Runtime: models.RuntimeBinary,
		EntryCommand:  []string{exe, "-test.run=^TestScoutHashHelper$"},
		SchemaVersion: "1.1", MinToolVersion: "1.0.0", TimeoutSec: 30, IdleTimeoutSec: 15,
	}
	b, _ := json.Marshal(m)
	if err := os.WriteFile(p, b, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestScoutTopicCrossBrandDedupAndOrphanCleanup(t *testing.T) {
	t.Setenv("GO_WANT_SCOUT_HASH_HELPER", "1")
	t.Setenv("YTDLP_POT_PROVIDER_URL", "http://127.0.0.1:4416")
	root := setupTestPipelineRoot(t)
	setupScoutHashManifest(t, root)
	store := openRegressStore(t, root)
	ctx := context.Background()

	seedBrand(t, store, "brand_a", "en-US")
	seedBrand(t, store, "brand_b", "en-US")
	topicA, err := store.CreateTopic(ctx, "brand_a", "GTA 6", nil, regressNow)
	if err != nil {
		t.Fatal(err)
	}
	_, err = store.InsertTopicShots(ctx, topicA.ID, []db.TopicShot{{
		FilePath: filepath.Join(root, "a.mp4"), ThumbPath: filepath.Join(root, "a.jpg"),
		DurationMs: 3000, SourceURL: "https://youtu.be/other",
		DHash: "aaaaaaaaaaaaaaaa", PHash: "bbbbbbbbbbbbbbbb",
	}}, regressNow)
	if err != nil {
		t.Fatal(err)
	}
	topicB, err := store.CreateTopic(ctx, "brand_b", "Vice City", nil, regressNow)
	if err != nil {
		t.Fatal(err)
	}

	cfg := config.Config{
		LLMProvider: "openai", LLMBaseURL: "http://127.0.0.1:1/v1", LLMAPIKey: "k", LLMModel: "m",
		IngestMaxHeight: 1080, FFMPEGEncoder: "auto", JitterMinMinutes: -15, JitterMaxMinutes: 25,
	}
	gate, _ := sanity.LoadDir(filepath.Join(root, "config"))
	cat, _ := recipes.LoadDir(filepath.Join(root, "config", "recipes"))
	cache := llm.NewCache(filepath.Join(root, "data", "cache"))
	eng := &Engine{
		Root: root, Config: cfg, Store: store, Runner: runner.New(orchestrator.NewPools(1, 2, 2), nil, nil, nil),
		LLM: llm.NewClient(cfg, cache, nil), Cache: cache, Sanity: gate, Recipes: cat,
		Layout: toolchain.Resolve(root), Now: func() time.Time { return regressNow },
	}

	// Case 1: One raced duplicate + one unique shot -> duplicate dropped & files unlinked, unique kept.
	res, err := eng.scoutTopic(ctx, topicB.ID)
	if err != nil {
		t.Fatalf("scoutTopic err=%v", err)
	}
	if res.ShotsAdded != 1 {
		t.Fatalf("ShotsAdded=%d want 1", res.ShotsAdded)
	}
	req := readRequest(t, filepath.Join(root, "temp", topicB.ID, "scout", "request.json"))
	if req["pot_provider_url"] != "http://127.0.0.1:4416" {
		t.Fatalf("pot_provider_url=%v want http://127.0.0.1:4416", req["pot_provider_url"])
	}
	existingHashes, ok := req["existing_hashes"].([]any)
	if !ok || len(existingHashes) != 1 {
		t.Fatalf("existing_hashes=%v want 1 entry", req["existing_hashes"])
	}

	bShotsDir := filepath.Join(root, "data", "assets", "topics", topicB.ID, "shots")
	for _, orphan := range []string{
		filepath.Join(bShotsDir, "raced_dup.mp4"),
		filepath.Join(bShotsDir, "thumbs", "raced_dup.jpg"),
		filepath.Join(bShotsDir, "thumbs", "raced_dup.first.jpg"),
		filepath.Join(bShotsDir, "thumbs", "raced_dup.last.jpg"),
	} {
		if _, statErr := os.Stat(orphan); !os.IsNotExist(statErr) {
			t.Errorf("orphaned duplicate file was not removed: %s", orphan)
		}
	}
	if _, statErr := os.Stat(filepath.Join(bShotsDir, "unique_shot.mp4")); statErr != nil {
		t.Errorf("unique shot should remain on disk: %v", statErr)
	}
	saved, err := store.ListTopicShots(ctx, topicB.ID)
	if err != nil || len(saved) != 1 || saved[0].DHash != "0000000000000000" || saved[0].PHash != "1111111111111111" {
		t.Fatalf("saved shots=%+v err=%v", saved, err)
	}

	// Case 2: Zero shots survive after dedup -> no crash, orphaned files removed.
	t.Setenv("SCOUT_HASH_ALL_DUPS", "1")
	topicC, err := store.CreateTopic(ctx, "brand_b", "Empty After Dedup", nil, regressNow)
	if err != nil {
		t.Fatal(err)
	}
	resZero, err := eng.scoutTopic(ctx, topicC.ID)
	if err != nil || resZero.ShotsAdded != 0 {
		t.Fatalf("zero-surviving scoutTopic res=%+v err=%v", resZero, err)
	}
	cShotsDir := filepath.Join(root, "data", "assets", "topics", topicC.ID, "shots")
	for _, orphan := range []string{
		filepath.Join(cShotsDir, "dup_only.mp4"),
		filepath.Join(cShotsDir, "thumbs", "dup_only.jpg"),
		filepath.Join(cShotsDir, "thumbs", "dup_only.first.jpg"),
		filepath.Join(cShotsDir, "thumbs", "dup_only.last.jpg"),
	} {
		if _, statErr := os.Stat(orphan); !os.IsNotExist(statErr) {
			t.Errorf("orphaned file after zero-surviving dedup remains: %s", orphan)
		}
	}
}

func TestIngestPassesPotProviderURL(t *testing.T) {
	t.Setenv("GO_WANT_PIPE_HELPER", "1")
	t.Setenv("YTDLP_POT_PROVIDER_URL", "http://127.0.0.1:4416")
	root := setupTestPipelineRoot(t)
	store := openRegressStore(t, root)
	ctx := context.Background()
	src, _, err := store.AddOrGetSource(ctx, "https://youtu.be/pot_test", regressNow)
	if err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{
		IngestMaxHeight: 1080, IngestMaxSourceMinutes: 45, DiskMinFreeGB: 1,
	}
	cat, _ := recipes.LoadDir(filepath.Join(root, "config", "recipes"))
	eng := &Engine{
		Root: root, Config: cfg, Store: store, Runner: runner.New(orchestrator.NewPools(1, 2, 2), nil, nil, nil),
		Recipes: cat, Now: func() time.Time { return regressNow },
	}
	var sum RunSummary
	if err := eng.processPendingSources(ctx, "boot-pot", &sum); err != nil {
		t.Fatalf("processPendingSources err=%v", err)
	}
	req := readRequest(t, filepath.Join(root, "temp", src.ID, "request.json"))
	if req["pot_provider_url"] != "http://127.0.0.1:4416" {
		t.Fatalf("yt_dlp ingest payload pot_provider_url=%v want http://127.0.0.1:4416", req["pot_provider_url"])
	}
}
