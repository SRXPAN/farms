package server

import (
	"context"
	"testing"

	"farms/internal/config"
	"farms/internal/pipeline"
	"farms/internal/scheduler"
)

// The autopilot switch is saved before it changes; when the save fails nothing changes, so a
// restart never brings back a state the owner did not choose.
func TestAutopilotSwitchPersistsFirst(t *testing.T) {
	srv, store, _ := newTestServer(t)
	srv.loop = scheduler.New(pipeline.PassOptions{Store: store}, config.Growth{Persist: true}, nil)
	ctx := context.Background()
	if err := srv.setAutopilot(ctx, true); err != nil {
		t.Fatal(err)
	}
	if v, ok, err := store.GetRuntimeState(ctx, "autopilot_enabled"); err != nil || !ok || v != "true" {
		t.Fatal(v, ok, err)
	}
	_ = store.Close()
	if err := srv.setAutopilot(ctx, false); err == nil {
		t.Fatal("a failed save must be reported instead of switching silently")
	}
}
