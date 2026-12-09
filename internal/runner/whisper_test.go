package runner

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"farms/internal/models"
	"farms/internal/orchestrator"
)

// TestWhisperHelperProcess simulates a CTranslate2 native CUDA crash (0xC0000409) after item-1
// and clean completion of remaining items when re-invoked with device=cpu.
func TestWhisperHelperProcess(t *testing.T) {
	if os.Getenv("GO_WANT_WHISPER_HELPER") != "1" {
		return
	}
	raw, _ := io.ReadAll(os.Stdin)
	var req models.AdapterRequest
	_ = json.Unmarshal(raw, &req)

	device, _ := req.Payload["device"].(string)
	var resItems []models.AdapterItemResult

	for i, it := range req.Items {
		if device == "cuda" && i == 1 {
			// Simulate CTranslate2 Windows native crash (0xC0000409) before completing item-2.
			os.Exit(255)
		}
		art := filepath.Join(req.Workdir, it.ItemID+".transcript.json")
		_ = os.WriteFile(art, []byte(`{"device":"`+device+`","segments":[]}`), 0o644)
		ev := models.PipelineEvent{
			Type:         "event",
			JobID:        req.JobID,
			ItemID:       it.ItemID,
			Stage:        req.Stage,
			Status:       models.NodeDone,
			ProgressPct:  100,
			StepLabel:    "ok:" + device,
			ArtifactPath: &art,
			Timestamp:    time.Now().UTC(),
		}
		b, _ := json.Marshal(ev)
		_, _ = os.Stdout.Write(append(b, '\n'))
		resItems = append(resItems, models.AdapterItemResult{
			ItemID: it.ItemID,
			OK:     true,
			Data:   map[string]any{"transcript_path": art},
		})
	}

	res := models.AdapterResult{Type: "result", OK: true, Items: resItems}
	b, _ := json.Marshal(res)
	_, _ = os.Stdout.Write(append(b, '\n'))
	os.Exit(0)
}

func TestExecuteWithCPUFallbackPreservesCompletedItems(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}

	r := New(orchestrator.NewPools(1, 2, 2), nil, nil, nil)
	workdir := t.TempDir()
	out, execErr := r.ExecuteWithCPUFallback(context.Background(), Call{
		Manifest: models.AdapterManifest{
			Name:           "faster-whisper",
			Stage:          models.StageIngestion,
			Runtime:        models.RuntimeBinary,
			GPURequired:    true,
			EntryCommand:   []string{exe, "-test.run=^TestWhisperHelperProcess$"},
			SchemaVersion:  "1.1",
			MinToolVersion: "1.0.0",
			TimeoutSec:     15,
			IdleTimeoutSec: 5,
			SupportsBatch:  true,
		},
		Request: models.AdapterRequest{
			JobID:         "src_whisper_fb",
			Stage:         models.StageIngestion,
			SchemaVersion: "1.1",
			Workdir:       workdir,
			Payload:       map[string]any{"model": "small"},
			Items: []models.AdapterRequestItem{
				{ItemID: "item-1", Payload: map[string]any{}},
				{ItemID: "item-2", Payload: map[string]any{}},
			},
		},
		Env: append(os.Environ(), "GO_WANT_WHISPER_HELPER=1"),
	}, true)

	if execErr != nil {
		t.Fatalf("expected CPU fallback to succeed, got err=%v (core=%s reason=%s)", execErr, out.CoreErr, out.ErrorReason)
	}
	if len(out.DoneItems) != 2 || out.DoneItems["item-1"] == "" || out.DoneItems["item-2"] == "" {
		t.Fatalf("expected both item-1 and item-2 in DoneItems, got %+v", out.DoneItems)
	}
	if out.Result == nil || !out.Result.OK || len(out.Result.Items) != 2 {
		t.Fatalf("expected merged 2-item AdapterResult, got %+v", out.Result)
	}

	// Verify item-1 kept its CUDA run artifact and was NOT re-run on CPU, while item-2 ran on CPU.
	b1, _ := os.ReadFile(out.DoneItems["item-1"])
	b2, _ := os.ReadFile(out.DoneItems["item-2"])
	if string(b1) != `{"device":"cuda","segments":[]}` {
		t.Errorf("item-1 should preserve CUDA artifact, got %s", string(b1))
	}
	if string(b2) != `{"device":"cpu","segments":[]}` {
		t.Errorf("item-2 should be produced by CPU fallback, got %s", string(b2))
	}
}
