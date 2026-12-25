package runner

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"farms/internal/events"
	"farms/internal/models"
	"farms/internal/orchestrator"
)

// TestHangHelperProcess is a fake adapter for the hang tests (GO_WANT_HANG_HELPER=1).
func TestHangHelperProcess(t *testing.T) {
	if os.Getenv("GO_WANT_HANG_HELPER") != "1" {
		return
	}
	switch os.Getenv("HANG_MODE") {
	case "ignore_stdin": // never reads the request, so a large write cannot finish
		time.Sleep(60 * time.Second)
	case "linger_after_result": // answers, closes stdout, then does not exit
		_, _ = io.ReadAll(os.Stdin)
		b, _ := json.Marshal(models.AdapterResult{Type: "result", OK: true, Data: map[string]any{"done": true}})
		fmt.Println(string(b))
		_ = os.Stdout.Close()
		time.Sleep(60 * time.Second)
	}
	os.Exit(0)
}

func hangCall(t *testing.T, mode string, payload map[string]any) Call {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return Call{
		Manifest: models.AdapterManifest{Name: "hang-" + mode, Stage: models.StageRenderer, Runtime: models.RuntimeBinary,
			EntryCommand: []string{exe, "-test.run=^TestHangHelperProcess$"}, SchemaVersion: "1.1", MinToolVersion: "1.0.0",
			TimeoutSec: 30, IdleTimeoutSec: 1},
		Request: models.AdapterRequest{JobID: "job_1", Stage: models.StageRenderer, SchemaVersion: "1.1", Workdir: t.TempDir(), Payload: payload},
		Env:     append(os.Environ(), "GO_WANT_HANG_HELPER=1", "HANG_MODE="+mode),
	}
}

// An adapter that never reads stdin used to block the request write before the watchdog started.
func TestWatchdogCoversRequestWrite(t *testing.T) {
	r := New(orchestrator.NewPools(1, 2, 2), events.NewBus(nil, events.NewRedactor()), events.NewRedactor(), nil)
	start := time.Now()
	out, err := r.Execute(context.Background(), hangCall(t, "ignore_stdin", map[string]any{"blob": strings.Repeat("x", 4<<20)}))
	if err == nil || out.CoreErr != models.CoreErrTimeout {
		t.Fatalf("expected a timeout, got err=%v core=%s", err, out.CoreErr)
	}
	if time.Since(start) > 8*time.Second {
		t.Fatalf("the stuck write was not stopped in time: %v", time.Since(start))
	}
}

// A process that outlives its stdout used to block Wait forever; the result it delivered counts.
func TestWatchdogStopsProcessLingeringAfterResult(t *testing.T) {
	r := New(orchestrator.NewPools(1, 2, 2), events.NewBus(nil, events.NewRedactor()), events.NewRedactor(), nil)
	start := time.Now()
	out, err := r.Execute(context.Background(), hangCall(t, "linger_after_result", map[string]any{}))
	if err != nil || out.Result == nil || !out.Result.OK || out.Result.Data["done"] != true {
		t.Fatalf("the delivered result must count: err=%v out=%+v", err, out)
	}
	if time.Since(start) > 8*time.Second {
		t.Fatalf("the lingering process was not stopped in time: %v", time.Since(start))
	}
}
