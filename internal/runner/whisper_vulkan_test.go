package runner

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"farms/internal/models"
	"farms/internal/orchestrator"
)

func TestExecuteWhisperWithoutPinnedHashNeverStartsVulkan(t *testing.T) {
	dir := t.TempDir()
	script := filepath.Join(dir, "mock.py")
	pyCode := `import json, sys
req = json.loads(sys.stdin.read())
p = req.get("payload") or {}
print(json.dumps({"type":"result","ok":p.get("backend") != "whisper_cpp_vulkan" and p.get("device") == "cpu","error_code":"TRANSIENT_ERROR","error_reason":"vulkan started"}), flush=True)
`
	if err := os.WriteFile(script, []byte(pyCode), 0o600); err != nil {
		t.Fatal(err)
	}
	py := filepath.Join("..", "..", "adapters", "ingestion", "faster_whisper", ".venv", "Scripts", "python.exe")
	if _, err := os.Stat(py); err != nil {
		py = "python"
	}
	call := Call{
		Manifest: models.AdapterManifest{
			Name: "faster-whisper", Stage: models.StageIngestion, Runtime: "uv-python",
			EntryCommand: []string{py, script}, SchemaVersion: "1.1", MinToolVersion: "1.0.0",
			TimeoutSec: 15, IdleTimeoutSec: 10,
		},
		AdapterDir: dir,
		Request:    models.AdapterRequest{JobID: "job_nohash", Stage: models.StageIngestion, SchemaVersion: "1.1", Workdir: dir},
	}
	r := New(orchestrator.NewPools(1, 2, 2), nil, nil, nil)
	for _, hash := range []string{"", "abc", strings.Repeat("zz", 32)} {
		if _, err := r.ExecuteWhisper(context.Background(), call, WhisperOptions{Backend: "whisper_cpp_vulkan", ModelSHA256: hash}); err != nil {
			t.Fatalf("hash %q: %v", hash, err)
		}
	}
}

func TestExecuteWhisperVulkanGPULockAndCPUFallback(t *testing.T) {
	dir := t.TempDir()
	doneFile := filepath.Join(dir, "t1.json")
	if err := os.WriteFile(doneFile, []byte(`{"segments":[{"text":"ok"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(dir, "mock_whisper.py")
	// Reads AdapterRequest JSON from stdin:
	// - When backend == whisper_cpp_vulkan: records item_1 DONE (real file), fails item_2 (simulating Vulkan OOM/error).
	// - When backend == faster_whisper (CPU fallback): returns remaining items cleanly.
	pyCode := `import json, os, sys
req = json.loads(sys.stdin.read())
p = req.get("payload") or {}
backend = p.get("backend", "")
if backend == "whisper_cpp_vulkan":
    art = os.path.join(req["workdir"], "t1.json")
    print(json.dumps({"type":"event","job_id":req["job_id"],"item_id":"item_1","stage":"ingestion","status":"DONE","progress_pct":50,"step_label":"vk","artifact_path":art,"timestamp":"2026-01-01T00:00:00.000Z"}), flush=True)
    print(json.dumps({"type":"result","ok":False,"error_code":"TRANSIENT_ERROR","error_reason":"vulkan oom"}), flush=True)
    sys.exit(1)
else:
    items = [{"item_id": it["item_id"], "ok": True, "data": {"transcript_path": it["item_id"] + ".json"}} for it in (req.get("items") or [])]
    print(json.dumps({"type":"result","ok":True,"items":items}), flush=True)
    sys.exit(0)
`
	if err := os.WriteFile(script, []byte(pyCode), 0o600); err != nil {
		t.Fatal(err)
	}
	py := filepath.Join("..", "..", "adapters", "ingestion", "faster_whisper", ".venv", "Scripts", "python.exe")
	if _, err := os.Stat(py); err != nil {
		py = "python"
	}
	pools := orchestrator.NewPools(1, 2, 2)
	r := New(pools, nil, nil, nil)
	call := Call{
		Manifest: models.AdapterManifest{
			Name: "faster-whisper", Stage: models.StageIngestion, Runtime: "uv-python",
			EntryCommand: []string{py, script}, SchemaVersion: "1.1", MinToolVersion: "1.0.0",
			TimeoutSec: 15, IdleTimeoutSec: 10, SupportsBatch: true,
		},
		AdapterDir: dir,
		Request: models.AdapterRequest{
			JobID: "job_vk", Stage: models.StageIngestion, SchemaVersion: "1.1", Workdir: dir,
			Items: []models.AdapterRequestItem{
				{ItemID: "item_1", Payload: map[string]any{"source_id": "s1"}},
				{ItemID: "item_2", Payload: map[string]any{"source_id": "s2"}},
			},
		},
	}

	// Hold GPU_LOCK in another goroutine to verify whisper_cpp_vulkan waits for GPU_LOCK.
	lockCtx, cancelLock := context.WithTimeout(context.Background(), 2*time.Second)
	release, err := pools.AcquireOrdered(lockCtx, orchestrator.GPULock())
	cancelLock()
	if err != nil {
		t.Fatal(err)
	}
	var finished atomic.Bool
	go func() {
		time.Sleep(120 * time.Millisecond)
		if finished.Load() {
			t.Error("whisper_cpp_vulkan bypassed GPU_LOCK while held")
		}
		release()
	}()

	out, execErr := r.ExecuteWhisper(context.Background(), call, WhisperOptions{
		Backend:     "whisper_cpp_vulkan",
		ModelSHA256: strings.Repeat("ab", 32),
		ProjectRoot: dir,
	})
	finished.Store(true)
	if execErr != nil {
		t.Fatalf("expected CPU fallback to succeed, got err=%v", execErr)
	}
	if out.DoneItems["item_1"] != doneFile {
		t.Fatalf("expected item_1 preserved from vulkan pass (%s), got %+v", doneFile, out.DoneItems)
	}
	if out.Result == nil || len(out.Result.Items) != 2 {
		b, _ := json.Marshal(out.Result)
		t.Fatalf("expected 2 merged item results, got %s", b)
	}
	// Verify GPU_LOCK is released after ExecuteWhisper returns.
	probeCtx, cancelProbe := context.WithTimeout(context.Background(), 500*time.Millisecond)
	rel2, lErr := pools.AcquireOrdered(probeCtx, orchestrator.GPULock())
	cancelProbe()
	if lErr != nil {
		t.Fatalf("GPU_LOCK remained held after fallback: %v", lErr)
	}
	rel2()
}
