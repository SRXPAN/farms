package server

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"farms/internal/config"
	"farms/internal/db"
	"farms/internal/pipeline"
	"farms/internal/scheduler"
)

// The queue of a copy is older than the channels: only a person switches the autopilot on again.
func TestAutopilotWaitsForAPersonAfterARestore(t *testing.T) {
	srv, store, root := newTestServer(t)
	ctx := context.Background()
	f, err := os.OpenFile(filepath.Join(root, ".env"), os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.WriteString("AUTOPILOT_ENABLED=true\n")
	_ = f.Close()
	srv.prepareLoop()
	if srv.loop == nil || !srv.loop.Settings.Enabled {
		t.Fatal("the fixture has no running autopilot")
	}
	if err := store.SetRuntimeState(ctx, db.RestoredQueue, "true", time.Now()); err != nil {
		t.Fatal(err)
	}
	srv.prepareLoop()
	if srv.loop.Settings.Enabled {
		t.Fatal("the autopilot started by itself over a restored queue")
	}
	srv.loop.Reload = nil // the keys of the fixture are not complete
	if err := srv.setAutopilot(ctx, true); err != nil {
		t.Fatal(err)
	}
	if mark, _, err := store.GetRuntimeState(ctx, db.RestoredQueue); err != nil || mark == "true" {
		t.Fatal(mark, err)
	}
	srv.prepareLoop()
	if !srv.loop.Settings.Enabled {
		t.Fatal("the decision of the person is forgotten")
	}
}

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
