package backup

import (
	"context"
	"database/sql"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"farms/internal/config"

	_ "modernc.org/sqlite"
)

// The whole off-drive chain with the real restic: the core's sync command, then the restore script.
// Skipped where restic is not installed (scripts/install_android_tools.ps1 -Download).
func TestRealResticBackupAndRestore(t *testing.T) {
	found, _ := filepath.Glob(filepath.Join("..", "..", "tools", "restic", "restic*.exe"))
	if len(found) == 0 {
		t.Skip("restic is not installed in tools/restic")
	}
	scripts, err := filepath.Abs(filepath.Join("..", "..", "scripts"))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	dir := t.TempDir()
	snapshot := filepath.Join(dir, "factory_20261226_120000.db")
	repo, password, out := filepath.Join(dir, "repo"), filepath.Join(dir, "pw"), filepath.Join(dir, "restored")
	conn, err := sql.Open("sqlite", snapshot)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = conn.Exec(`CREATE TABLE t(x); INSERT INTO t VALUES(1)`); err != nil {
		t.Fatal(err)
	}
	if err = conn.Close(); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(password, []byte("local-test-only"), 0o600); err != nil {
		t.Fatal(err)
	}
	if raw, err := exec.CommandContext(ctx, found[0], "init", "--repo", repo, "--password-file", password).CombinedOutput(); err != nil {
		t.Fatalf("restic init: %v\n%s", err, raw)
	}
	cfg := config.Config{Extras: map[string]string{
		"BACKUP_SYNC_CMD":      `powershell -NoProfile -ExecutionPolicy Bypass -File "` + filepath.Join(scripts, "backup_restic.ps1") + `"`,
		"RESTIC_REPOSITORY":    repo,
		"RESTIC_PASSWORD_FILE": password,
	}}
	if ran, err := Sync(ctx, cfg, snapshot); err != nil || !ran {
		t.Fatalf("sync: ran=%v err=%v", ran, err)
	}
	raw, err := exec.CommandContext(ctx, "powershell", "-NoProfile", "-ExecutionPolicy", "Bypass", "-File", filepath.Join(scripts, "restore_restic_verify.ps1"),
		"-Repository", repo, "-PasswordFile", password, "-TargetDir", out).CombinedOutput()
	if err != nil || !strings.Contains(string(raw), "quick_check=ok") {
		t.Fatalf("restore: %v\n%s", err, raw)
	}
}
