package backup

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"farms/internal/config"
)

func TestSyncOptionalCommand(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	src := filepath.Join(dir, "factory_20261215_120000.db")
	dst := filepath.Join(dir, "offsite.db")
	if err := os.WriteFile(src, []byte("sqlite-bytes"), 0o600); err != nil {
		t.Fatal(err)
	}

	// Empty BACKUP_SYNC_CMD is a clean no-op.
	if ran, err := Sync(ctx, config.Config{}, src); err != nil || ran {
		t.Fatalf("expected noop when unset: ran=%v err=%v", ran, err)
	}

	cmdStr := `copy /Y "%FACTORY_BACKUP_FILE%" "` + dst + `"`
	if runtime.GOOS != "windows" {
		cmdStr = `cp "$FACTORY_BACKUP_FILE" "` + dst + `"`
	}
	cfg := config.Config{Extras: map[string]string{"BACKUP_SYNC_CMD": cmdStr}}
	if ran, err := Sync(ctx, cfg, src); err != nil || !ran {
		t.Fatalf("expected BACKUP_SYNC_CMD to run: ran=%v err=%v", ran, err)
	}
	got, err := os.ReadFile(dst)
	if err != nil || string(got) != "sqlite-bytes" {
		t.Fatalf("synced backup mismatch: %q err=%v", string(got), err)
	}
}
