package pipeline

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"farms/internal/config"
	"farms/internal/db"
	"farms/internal/orchestrator"
	"farms/internal/recipes"
	"farms/internal/runner"
	"farms/internal/toolchain"
)

// ffprobeByFile mimics real files: the yt-dlp probe clip is 3 s video-only 360p, the audio-first
// download is audio-only, everything else is a 9:16 render.
func ffprobeByFile(_ context.Context, name string, args ...string) (string, error) {
	if name != "ffprobe" {
		return "", nil // cropdetect output: no crop lines
	}
	switch path := args[len(args)-1]; {
	case strings.HasSuffix(path, "probe.mp4"):
		return `{"streams":[{"codec_type":"video","width":640,"height":360}],"format":{"duration":"3.0"}}`, nil
	case strings.HasSuffix(path, "audio.webm"):
		return `{"streams":[{"codec_type":"audio"}],"format":{"duration":"600.0"}}`, nil
	default:
		return `{"streams":[{"codec_type":"video","width":1080,"height":1920,"duration":"30.0"},{"codec_type":"audio","duration":"30.0"}],"format":{"duration":"30.0"}}`, nil
	}
}

func ingestOnly(t *testing.T, dump string) (*db.Store, db.Source) {
	t.Helper()
	t.Setenv("GO_WANT_PIPE_HELPER", "1")
	t.Setenv("PIPE_HELPER_DUMP", dump)
	root := setupTestPipelineRoot(t)
	store := openRegressStore(t, root)
	ctx := context.Background()
	src, _, _ := store.AddOrGetSource(ctx, "https://www.youtube.com/watch?v=m1HCDm85r3I", regressNow)
	cat, _ := recipes.LoadDir(filepath.Join(root, "config", "recipes"))
	eng := &Engine{Root: root, Store: store, Recipes: cat, Layout: toolchain.Resolve(root),
		Config: config.Config{IngestMaxHeight: 1080, IngestMaxSourceMinutes: 45},
		Runner: runner.New(orchestrator.NewPools(1, 2, 2), nil, nil, nil), Now: func() time.Time { return regressNow },
		RunCmd: ffprobeByFile}
	var sum RunSummary
	if err := eng.processPendingSources(ctx, "boot-b6", &sum); err != nil {
		t.Fatal(err)
	}
	got, err := store.GetSource(ctx, src.ID)
	if err != nil {
		t.Fatal(err)
	}
	return store, got
}

// Regression B6: an audio-first YouTube donor (DASH: audio-only download + 3 s video-only probe)
// used to fail with INVALID_MEDIA "відсутня аудіодоріжка" because the probe was triaged as the donor.
func TestAudioFirstDonorUsesAudioTrackAndDumpJSONDuration(t *testing.T) {
	_, src := ingestOnly(t, `{"title":"Long Podcast","duration_sec":600,"width":1920,"height":1080}`)
	if src.Status != "TRIAGED" {
		t.Fatalf("audio-first donor must be TRIAGED, got %s (%v: %v)", src.Status, deref(src.ErrorCode), deref(src.ErrorReason))
	}
	if src.DurationSec == nil || *src.DurationSec != 600 {
		t.Errorf("duration must come from dump-json (600 s), not the 3 s probe: %v", src.DurationSec)
	}
	if !strings.Contains(src.TriageJSON, `"has_audio":true`) || !strings.Contains(src.TriageJSON, `"source_type":"long_talking"`) {
		t.Errorf("passport must see the audio track and classify long_talking: %s", src.TriageJSON)
	}
}

// Bug 3 + 5: a rejected donor keeps its metadata and a readable reason without "CODE: CODE:".
func TestRejectedDonorKeepsMetadataAndReadableReason(t *testing.T) {
	_, src := ingestOnly(t, `{"title":"Vertical Short","duration_sec":600,"width":1080,"height":1920}`)
	if src.Status != "FAILED" || deref(src.ErrorCode) != "UNSUPPORTED_SOURCE" {
		t.Fatalf("vertical donor must be FAILED/UNSUPPORTED_SOURCE, got %s %v", src.Status, deref(src.ErrorCode))
	}
	reason := deref(src.ErrorReason)
	if strings.HasPrefix(reason, "UNSUPPORTED_SOURCE") || !strings.Contains(reason, "вертикальне 9:16") {
		t.Errorf("reason must be readable and not repeat the code: %q", reason)
	}
	if src.Title != "Vertical Short" || src.DurationSec == nil || *src.DurationSec != 600 ||
		src.Width == nil || *src.Width != 1080 || src.SourceType == nil || *src.SourceType != "short_clean_vertical" {
		t.Errorf("metadata must be stored before FAILED: %+v", src)
	}
}

func deref(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}
