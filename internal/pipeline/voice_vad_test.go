package pipeline

import (
	"context"
	"path/filepath"
	"testing"

	"farms/internal/config"
	"farms/internal/db"
	"farms/internal/monetize"
	"farms/internal/orchestrator"
	"farms/internal/runner"
	"farms/internal/sanity"
)

func TestVoiceStoryPassesBrandVADTrimAndSileroDir(t *testing.T) {
	t.Setenv("GO_WANT_PIPE_HELPER", "1")
	root := setupTestPipelineRoot(t)
	store := openRegressStore(t, root)
	ctx := context.Background()

	seedBrand(t, store, "brand_vad_on", "en-US")
	seedBrand(t, store, "brand_vad_off", "en-US")
	if _, err := store.Writer().ExecContext(ctx, `UPDATE brands SET vad_trim_enabled=0 WHERE id='brand_vad_off'`); err != nil {
		t.Fatal(err)
	}

	gate, err := sanity.LoadDir(filepath.Join(root, "config"))
	if err != nil {
		t.Fatal(err)
	}
	eng := &Engine{
		Root:   root,
		Config: config.Config{TTSProvider: "auto"},
		Store:  store,
		Runner: runner.New(orchestrator.NewPools(1, 2, 2), nil, nil, nil),
		Sanity: gate,
	}
	sb := topicStoryboard{TopicID: "top_vad", AngleTitle: "VAD test", Scenes: make([]storyScene, 6)}
	for i := range sb.Scenes {
		sb.Scenes[i] = storyScene{Narration: storyScene16, Shot: i + 1}
	}
	preset := monetize.PresetFor(monetize.Short40)
	wantSilero := filepath.Join(root, "tools", "models", "silero")

	for _, tc := range []struct {
		brandID string
		wantVAD bool
	}{
		{"brand_vad_on", true},
		{"brand_vad_off", false},
	} {
		t.Run(tc.brandID, func(t *testing.T) {
			workdir := filepath.Join(root, "temp", tc.brandID)
			v := db.Variant{ID: "var_" + tc.brandID, BrandID: tc.brandID, Language: "en-US"}
			var sum RunSummary
			_, code, reason := eng.voiceStory(ctx, v, sb, workdir, preset, &sum)
			if code != "" {
				t.Fatalf("voiceStory failed (%s): %s", code, reason)
			}
			req := readRequest(t, filepath.Join(workdir, "request.json"))
			if got, _ := req["vad_trim"].(bool); got != tc.wantVAD {
				t.Errorf("vad_trim = %v, want %v", req["vad_trim"], tc.wantVAD)
			}
			if got, _ := req["silero_models_dir"].(string); got != wantSilero {
				t.Errorf("silero_models_dir = %q, want %q", got, wantSilero)
			}
		})
	}
}
