package runner

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"farms/internal/db"
	"farms/internal/events"
	"farms/internal/models"
	"farms/internal/orchestrator"
)

// TestHelperProcess acts as a deterministic cross-process adapter fixture when
// GO_WANT_HELPER_PROCESS=1 is set.
func TestHelperProcess(t *testing.T) {
	if os.Getenv("GO_WANT_HELPER_PROCESS") != "1" {
		return
	}
	mode := os.Getenv("HELPER_MODE")
	switch mode {
	case "grandchild_sleep":
		// Hold inherited stdout/stderr inside grandchild for 60s.
		time.Sleep(60 * time.Second)
	case "spawn_and_hang":
		exe, _ := os.Executable()
		child := exec.Command(exe, "-test.run=^TestHelperProcess$")
		child.Env = append(os.Environ(), "GO_WANT_HELPER_PROCESS=1", "HELPER_MODE=grandchild_sleep")
		child.Stdout = os.Stdout
		child.Stderr = os.Stderr
		if err := child.Start(); err != nil {
			os.Exit(1)
		}
		ev := models.PipelineEvent{
			Type:        "event",
			JobID:       "src_1",
			Stage:       models.StageIngestion,
			Status:      models.NodeRunning,
			ProgressPct: 10,
			StepLabel:   fmt.Sprintf("grandchild=%d", child.Process.Pid),
			Timestamp:   time.Now().UTC(),
		}
		b, _ := json.Marshal(ev)
		fmt.Println(string(b))
		time.Sleep(60 * time.Second)
	case "batch_partial_large":
		raw, _ := io.ReadAll(os.Stdin)
		var req models.AdapterRequest
		_ = json.Unmarshal(raw, &req)

		for i, it := range req.Items {
			if i == 2 {
				// Simulate poison-pill hang on item-3.
				time.Sleep(60 * time.Second)
			}
			artPath := filepath.Join(req.Workdir, it.ItemID+".mp4")
			_ = os.WriteFile(artPath, []byte("media-ok"), 0o644)
			ev := models.PipelineEvent{
				Type:         "event",
				JobID:        req.JobID,
				ItemID:       it.ItemID,
				Stage:        req.Stage,
				Status:       models.NodeDone,
				ProgressPct:  100,
				StepLabel:    strings.Repeat("x", 100*1024), // > 64KB JSONL line
				ArtifactPath: &artPath,
				Timestamp:    time.Now().UTC(),
			}
			b, _ := json.Marshal(ev)
			fmt.Println(string(b))
		}
	case "secret_leak":
		fmt.Fprintln(os.Stderr, "failed using socks5://alice:pw99@1.2.3.4:1080 and secret_tok_42")
		res := models.AdapterResult{
			Type:        "result",
			OK:          false,
			ErrorCode:   models.ErrProxyDown,
			ErrorReason: "proxy socks5://alice:pw99@1.2.3.4:1080 dead (secret_tok_42)",
		}
		b, _ := json.Marshal(res)
		fmt.Println(string(b))
	case "echo_workdir":
		raw, _ := io.ReadAll(os.Stdin)
		var req models.AdapterRequest
		_ = json.Unmarshal(raw, &req)
		b, _ := json.Marshal(models.AdapterResult{Type: "result", OK: true, Data: map[string]any{"workdir": req.Workdir}})
		fmt.Println(string(b))
	}
	os.Exit(0)
}

// Regression: adapters run with cwd = AdapterDir, so a relative workdir (CLI default --root ".")
// used to resolve inside the adapter folder. The runner must always send an absolute workdir.
func TestRunnerSendsAbsoluteWorkdir(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	projectRoot := t.TempDir()
	adapterDir := filepath.Join(projectRoot, "adapters", "ingestion", "fixture")
	_ = os.MkdirAll(adapterDir, 0o755)
	prev, _ := os.Getwd()
	if err := os.Chdir(projectRoot); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chdir(prev) }()

	r := New(orchestrator.NewPools(1, 2, 2), nil, events.NewRedactor(), nil)
	out, execErr := r.Execute(context.Background(), Call{
		Manifest: models.AdapterManifest{
			Name: "fixture", Stage: models.StageIngestion, Runtime: models.RuntimeBinary,
			EntryCommand:  []string{exe, "-test.run=^TestHelperProcess$"},
			SchemaVersion: "1.1", MinToolVersion: "1.0.0", TimeoutSec: 10, IdleTimeoutSec: 5,
		},
		AdapterDir: adapterDir,
		Request: models.AdapterRequest{
			JobID: "src_rel", Stage: models.StageIngestion, SchemaVersion: "1.1",
			Workdir: filepath.Join("temp", "src_rel"), Payload: map[string]any{},
		},
		Env: append(os.Environ(), "GO_WANT_HELPER_PROCESS=1", "HELPER_MODE=echo_workdir"),
	})
	if execErr != nil || out.Result == nil {
		t.Fatalf("Execute: %v (%+v)", execErr, out)
	}
	got, _ := out.Result.Data["workdir"].(string)
	want := filepath.Join(projectRoot, "temp", "src_rel")
	if resolved, _ := filepath.EvalSymlinks(projectRoot); resolved != "" {
		if g2, _ := filepath.EvalSymlinks(got); g2 != "" {
			got = g2
		}
		want = filepath.Join(resolved, "temp", "src_rel")
	}
	if !filepath.IsAbs(got) || !strings.EqualFold(filepath.Clean(got), filepath.Clean(want)) {
		t.Fatalf("adapter received workdir %q, want absolute %q", got, want)
	}
}

func TestRunnerGrandchildTreeKillAndPipeClosure(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}

	bus := events.NewBus(nil, events.NewRedactor())
	var grandchildPID int
	unsub := bus.Subscribe(func(ev models.PipelineEvent) {
		if strings.HasPrefix(ev.StepLabel, "grandchild=") {
			grandchildPID, _ = strconv.Atoi(strings.TrimPrefix(ev.StepLabel, "grandchild="))
		}
	})
	defer unsub()

	r := New(orchestrator.NewPools(1, 2, 2), bus, events.NewRedactor(), nil)
	start := time.Now()
	out, execErr := r.Execute(context.Background(), Call{
		Manifest: models.AdapterManifest{
			Name:           "hang-fixture",
			Stage:          models.StageIngestion,
			Runtime:        models.RuntimeBinary,
			EntryCommand:   []string{exe, "-test.run=^TestHelperProcess$"},
			SchemaVersion:  "1.1",
			MinToolVersion: "1.0.0",
			TimeoutSec:     30,
			IdleTimeoutSec: 1,
		},
		Request: models.AdapterRequest{
			JobID:         "src_1",
			Stage:         models.StageIngestion,
			SchemaVersion: "1.1",
			Workdir:       t.TempDir(),
			Payload:       map[string]any{},
		},
		Env: append(os.Environ(), "GO_WANT_HELPER_PROCESS=1", "HELPER_MODE=spawn_and_hang"),
	})
	elapsed := time.Since(start)

	if execErr == nil || out.CoreErr != models.CoreErrTimeout {
		t.Fatalf("expected CoreErrTimeout, got err=%v coreErr=%s", execErr, out.CoreErr)
	}
	if elapsed > 6*time.Second {
		t.Fatalf("Execute took %v — pipe handles may still be open in parent/grandchild", elapsed)
	}
	if grandchildPID <= 0 {
		t.Fatalf("expected grandchild PID to be reported before hang")
	}

	// Verify grandchild died with the Job Object.
	time.Sleep(150 * time.Millisecond)
	if proc, findErr := os.FindProcess(grandchildPID); findErr == nil {
		// On Windows FindProcess opens the process handle; Signal(nil) or Wait isn't portable,
		// so verify via tasklist or wait non-blocking? Wait: check if process is still alive via tasklist.
		_ = proc
		chk := exec.Command("tasklist", "/FI", fmt.Sprintf("PID eq %d", grandchildPID), "/NH")
		raw, _ := chk.CombinedOutput()
		if strings.Contains(string(raw), strconv.Itoa(grandchildPID)) {
			t.Fatalf("grandchild PID %d survived Job Object termination: %s", grandchildPID, string(raw))
		}
	}
}

func TestRunnerBatchLargePayloadAndPoisonPill(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}

	dir := t.TempDir()
	store, err := db.Open(filepath.Join(dir, "factory.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = store.Close() }()
	ctx := context.Background()
	if err := store.MigrateDir(ctx, filepath.Join("..", "..", "migrations")); err != nil {
		t.Fatal(err)
	}

	bus := events.NewBus(store, events.NewRedactor())
	r := New(orchestrator.NewPools(1, 2, 2), bus, events.NewRedactor(), nil)

	workdir := filepath.Join(dir, "work")
	_ = os.MkdirAll(workdir, 0o755)

	out, execErr := r.Execute(ctx, Call{
		Manifest: models.AdapterManifest{
			Name:           "batch-fixture",
			Stage:          models.StageMutator,
			Runtime:        models.RuntimeBinary,
			GPURequired:    true,
			EntryCommand:   []string{exe, "-test.run=^TestHelperProcess$"},
			SchemaVersion:  "1.1",
			MinToolVersion: "1.0.0",
			TimeoutSec:     10,
			IdleTimeoutSec: 1,
			SupportsBatch:  true,
		},
		Request: models.AdapterRequest{
			JobID:         "src_batch",
			Stage:         models.StageMutator,
			SchemaVersion: "1.1",
			Workdir:       workdir,
			Payload:       map[string]any{},
			Items: []models.AdapterRequestItem{
				{ItemID: "item-1", Payload: map[string]any{}},
				{ItemID: "item-2", Payload: map[string]any{}},
				{ItemID: "item-3", Payload: map[string]any{}},
			},
		},
		Env: append(os.Environ(), "GO_WANT_HELPER_PROCESS=1", "HELPER_MODE=batch_partial_large"),
		ItemBrands: map[string]string{
			"item-1": "brand_01",
			"item-2": "brand_02",
			"item-3": "brand_03",
		},
		ItemEntities: map[string]EntityRef{
			"item-1": {Type: models.EntityVariant, ID: "var_1"},
			"item-2": {Type: models.EntityVariant, ID: "var_2"},
			"item-3": {Type: models.EntityVariant, ID: "var_3"},
		},
	})

	if execErr == nil || out.CoreErr != models.CoreErrTimeout {
		t.Fatalf("expected CoreErrTimeout from poison-pill item-3, got err=%v coreErr=%s", execErr, out.CoreErr)
	}
	if len(out.DoneItems) != 2 || out.DoneItems["item-1"] == "" || out.DoneItems["item-2"] == "" {
		t.Fatalf("expected item-1 and item-2 preserved in DoneItems, got %+v", out.DoneItems)
	}
	if _, has3 := out.DoneItems["item-3"]; has3 {
		t.Fatalf("item-3 should not be marked done")
	}

	var brand1, entity1 string
	if err := store.Reader().QueryRowContext(ctx,
		"SELECT brand_id, entity_id FROM pipeline_events WHERE item_id='item-1' LIMIT 1",
	).Scan(&brand1, &entity1); err != nil {
		t.Fatalf("query persisted item-1 event: %v", err)
	}
	if brand1 != "brand_01" || entity1 != "var_1" {
		t.Fatalf("expected injected brand_01/var_1, got %q/%q", brand1, entity1)
	}
}

func TestRunnerBlocksSecretInArgvAndRedactsOutput(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}

	red := events.NewRedactor("secret_tok_42")
	r := New(nil, nil, red, nil)

	_, argErr := r.Execute(context.Background(), Call{
		Manifest: models.AdapterManifest{
			Name:           "bad-argv",
			Stage:          models.StagePublisher,
			Runtime:        models.RuntimeBinary,
			EntryCommand:   []string{exe, "--token=secret_tok_42"},
			SchemaVersion:  "1.1",
			MinToolVersion: "1.0.0",
			TimeoutSec:     10,
			IdleTimeoutSec: 5,
		},
		Request: models.AdapterRequest{
			JobID: "j1", Stage: models.StagePublisher, SchemaVersion: "1.1", Workdir: t.TempDir(), Payload: map[string]any{},
		},
	})
	if !errors.Is(argErr, ErrSecretInArgv) {
		t.Fatalf("expected ErrSecretInArgv, got %v", argErr)
	}

	out, _ := r.Execute(context.Background(), Call{
		Manifest: models.AdapterManifest{
			Name:           "leak-fixture",
			Stage:          models.StagePublisher,
			Runtime:        models.RuntimeBinary,
			EntryCommand:   []string{exe, "-test.run=^TestHelperProcess$"},
			SchemaVersion:  "1.1",
			MinToolVersion: "1.0.0",
			TimeoutSec:     10,
			IdleTimeoutSec: 5,
		},
		Request: models.AdapterRequest{
			JobID: "j2", Stage: models.StagePublisher, SchemaVersion: "1.1", Workdir: t.TempDir(), Payload: map[string]any{},
		},
		Env: append(os.Environ(), "GO_WANT_HELPER_PROCESS=1", "HELPER_MODE=secret_leak"),
	})
	for _, check := range []string{out.Stderr, out.ErrorReason, out.Result.ErrorReason} {
		if strings.Contains(check, "pw99") || strings.Contains(check, "secret_tok_42") {
			t.Fatalf("secret leaked in runner output: %s", check)
		}
	}
}

func TestLoadManifestValidation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "adapter.json")
	valid := `{
  "name": "faster-whisper",
  "stage": "ingestion",
  "runtime": "uv-python",
  "gpu_required": true,
  "entry_command": ["uv", "run", "main.py"],
  "schema_version": "1.1",
  "min_tool_version": "1.0.0",
  "timeout_sec": 600,
  "idle_timeout_sec": 90,
  "supports_batch": true
}`
	if err := os.WriteFile(path, []byte(valid), 0o644); err != nil {
		t.Fatal(err)
	}
	m, err := LoadManifest(path)
	if err != nil {
		t.Fatalf("LoadManifest valid failed: %v", err)
	}
	if m.TimeoutSec != 600 || !m.SupportsBatch {
		t.Errorf("unexpected manifest fields: %+v", m)
	}

	invalid := `{"name":"bad","unknown_field":1}`
	if err := os.WriteFile(path, []byte(invalid), 0o644); err == nil {
		if _, lErr := LoadManifest(path); lErr == nil {
			t.Fatalf("expected LoadManifest to reject unknown/missing fields")
		}
	}
	_ = bufio.MaxScanTokenSize
}

func TestWithUTF8ForcesPythonStdioEncoding(t *testing.T) {
	env := withUTF8([]string{"PATH=C:\bin", "PYTHONIOENCODING=cp1251", "pythonutf8=0"})
	joined := strings.Join(env, "\n")
	if !strings.Contains(joined, "PYTHONUTF8=1") || !strings.Contains(joined, "PYTHONIOENCODING=utf-8") {
		t.Fatalf("UTF-8 vars missing: %v", env)
	}
	if strings.Contains(joined, "cp1251") || strings.Contains(joined, "pythonutf8=0") || !strings.Contains(joined, "PATH=C:\bin") {
		t.Fatalf("inherited encodings must be overridden, other vars kept: %v", env)
	}
}
