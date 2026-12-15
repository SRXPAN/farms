package backup

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"farms/internal/config"
)

// Sync runs the optional user-configured BACKUP_SYNC_CMD after a verified SQLite backup.
// Passes FACTORY_BACKUP_FILE and FACTORY_BACKUP_DIR in a filtered environment without leaking secrets.
// When BACKUP_SYNC_CMD is empty, Sync is a no-op and returns (false, nil).
func Sync(ctx context.Context, cfg config.Config, backupFile string) (bool, error) {
	raw, _ := cfg.LookupSecret("BACKUP_SYNC_CMD")
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return false, nil
	}
	absFile, err := filepath.Abs(backupFile)
	if err != nil {
		return false, err
	}
	runCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()

	cmd := shellCommand(runCtx, raw)
	cmd.Dir = filepath.Dir(absFile)
	cmd.Env = append(config.AdapterEnv(),
		"FACTORY_BACKUP_FILE="+absFile,
		"FACTORY_BACKUP_DIR="+filepath.Dir(absFile),
	)
	if out, err := cmd.CombinedOutput(); err != nil {
		snippet := strings.TrimSpace(string(out))
		if len(snippet) > 240 {
			snippet = snippet[:240]
		}
		if snippet != "" {
			return true, fmt.Errorf("BACKUP_SYNC_CMD: %w (%s)", err, snippet)
		}
		return true, fmt.Errorf("BACKUP_SYNC_CMD: %w", err)
	}
	if _, err := os.Stat(absFile); err != nil {
		return true, fmt.Errorf("BACKUP_SYNC_CMD пошкодив локальний бекап: %w", err)
	}
	return true, nil
}
