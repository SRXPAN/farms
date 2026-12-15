package diskguard

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestQuotasPruneLogsAutostartAndCompletedCache(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	now := time.Now().UTC()
	oldTime := now.Add(-20 * 24 * time.Hour)

	// 1. 55 screenshots in logs/devices (oldest 5 older than 14d should be pruned, newest 50 kept).
	devDir := filepath.Join(root, "logs", "devices")
	if err := os.MkdirAll(devDir, 0o755); err != nil {
		t.Fatal(err)
	}
	for i := range 55 {
		p := filepath.Join(devDir, fmt.Sprintf("shot_%02d.png", i))
		if err := os.WriteFile(p, []byte("png"), 0o600); err != nil {
			t.Fatal(err)
		}
		mt := now.Add(-time.Duration(55-i) * time.Minute)
		if i < 5 {
			mt = oldTime.Add(time.Duration(i) * time.Minute)
		}
		_ = os.Chtimes(p, mt, mt)
	}

	// 2. Oversized autostart.log (> 10 MiB) should be trimmed to 1 MiB.
	autoLog := filepath.Join(root, "logs", "autostart.log")
	if err := os.WriteFile(autoLog, make([]byte, autostartLogMaxBytes+2048), 0o600); err != nil {
		t.Fatal(err)
	}

	// 3. Completed cache dir older than 14d (not protected) should be pruned; protected dir kept.
	doneCache := filepath.Join(root, "data", "cache", "src_done")
	keepCache := filepath.Join(root, "data", "cache", "src_active")
	_ = os.MkdirAll(doneCache, 0o755)
	_ = os.MkdirAll(keepCache, 0o755)
	doneFile := filepath.Join(doneCache, "llm.json")
	keepFile := filepath.Join(keepCache, "llm.json")
	_ = os.WriteFile(doneFile, []byte("{}"), 0o600)
	_ = os.WriteFile(keepFile, []byte("{}"), 0o600)
	_ = os.Chtimes(doneFile, oldTime, oldTime)
	_ = os.Chtimes(keepFile, oldTime, oldTime)

	var r Report
	if err := r.cleanQuotas(ctx, root, map[string]bool{"src_active": true}, now); err != nil {
		t.Fatal(err)
	}
	entries, _ := os.ReadDir(devDir)
	if len(entries) != 50 {
		t.Fatalf("expected 50 screenshots kept, got %d", len(entries))
	}
	if st, err := os.Stat(autoLog); err != nil || st.Size() != autostartLogKeepTail {
		t.Fatalf("expected autostart.log trimmed to %d, got %+v err=%v", autostartLogKeepTail, st, err)
	}
	if _, err := os.Stat(doneFile); !os.IsNotExist(err) {
		t.Fatalf("expected expired completed cache removed, err=%v", err)
	}
	if _, err := os.Stat(keepFile); err != nil {
		t.Fatalf("expected protected cache preserved, err=%v", err)
	}
}
