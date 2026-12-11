package server

import (
	"context"
	"testing"
	"time"

	"farms/internal/backup"
)

func TestMaintenanceStartupBackup(t *testing.T) {
	t.Setenv("TELEGRAM_CHAT_ID", "")
	s, _, root := newTestServer(t)
	stop := s.startMaintenance(context.Background())
	defer stop()
	until := time.Now().Add(5 * time.Second)
	for time.Now().Before(until) {
		last, err := backup.Latest(root)
		if err != nil {
			t.Fatal(err)
		}
		if !last.IsZero() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("missing startup snapshot")
}
