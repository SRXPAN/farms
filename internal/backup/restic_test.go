package backup

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"farms/internal/config"
	"farms/internal/db"
)

func TestSyncForwardsResticEnvWithoutPasswordLeak(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	src := filepath.Join(dir, "factory_20261225_120000.db")
	envDump := filepath.Join(dir, "env_dump.txt")
	pwFile := filepath.Join(dir, "restic.pw")
	repoDir := filepath.Join(dir, "restic-repo")
	const secretPass = "SuperSecretResticPassphrase!98765"

	if err := os.WriteFile(src, []byte("sqlite-bytes"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(pwFile, []byte(secretPass+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	// Ensure a stray RESTIC_PASSWORD in the parent process is NOT forwarded by AdapterEnv.
	t.Setenv("RESTIC_PASSWORD", secretPass)

	cmdStr := `echo REPO=%RESTIC_REPOSITORY%> "` + envDump + `" & echo PWFILE=%RESTIC_PASSWORD_FILE%>> "` + envDump + `" & echo RAWPW=%RESTIC_PASSWORD%>> "` + envDump + `"`
	if runtime.GOOS != "windows" {
		cmdStr = `printf 'REPO=%s\nPWFILE=%s\nRAWPW=%s\n' "$RESTIC_REPOSITORY" "$RESTIC_PASSWORD_FILE" "$RESTIC_PASSWORD" > "` + envDump + `"`
	}
	cfg := config.Config{
		Extras: map[string]string{
			"BACKUP_SYNC_CMD":      cmdStr,
			"RESTIC_REPOSITORY":    repoDir,
			"RESTIC_PASSWORD_FILE": pwFile,
		},
	}

	ran, err := Sync(ctx, cfg, src)
	if err != nil || !ran {
		t.Fatalf("Sync failed: ran=%v err=%v", ran, err)
	}
	dumpBytes, err := os.ReadFile(envDump)
	if err != nil {
		t.Fatal(err)
	}
	dump := string(dumpBytes)
	if !strings.Contains(dump, "REPO="+repoDir) {
		t.Fatalf("expected RESTIC_REPOSITORY forwarded, got %q", dump)
	}
	if !strings.Contains(dump, "PWFILE="+pwFile) {
		t.Fatalf("expected RESTIC_PASSWORD_FILE forwarded, got %q", dump)
	}
	if strings.Contains(dump, secretPass) {
		t.Fatalf("secret password leaked into child environment: %q", dump)
	}
}

func TestSyncOmitsUnsetResticEnv(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	src := filepath.Join(dir, "factory_20261225_120001.db")
	envDump := filepath.Join(dir, "env_unset.txt")
	if err := os.WriteFile(src, []byte("sqlite-bytes"), 0o600); err != nil {
		t.Fatal(err)
	}

	cmdStr := `echo REPO=[%RESTIC_REPOSITORY%]> "` + envDump + `" & echo PWFILE=[%RESTIC_PASSWORD_FILE%]>> "` + envDump + `"`
	if runtime.GOOS != "windows" {
		cmdStr = `printf 'REPO=[%s]\nPWFILE=[%s]\n' "$RESTIC_REPOSITORY" "$RESTIC_PASSWORD_FILE" > "` + envDump + `"`
	}
	cfg := config.Config{Extras: map[string]string{"BACKUP_SYNC_CMD": cmdStr}}
	if ran, err := Sync(ctx, cfg, src); err != nil || !ran {
		t.Fatalf("Sync failed: ran=%v err=%v", ran, err)
	}
	dumpBytes, err := os.ReadFile(envDump)
	if err != nil {
		t.Fatal(err)
	}
	dump := string(dumpBytes)
	if runtime.GOOS == "windows" {
		// Unset vars stay literal %VAR% in cmd.exe.
		if !strings.Contains(dump, "REPO=[%RESTIC_REPOSITORY%]") || !strings.Contains(dump, "PWFILE=[%RESTIC_PASSWORD_FILE%]") {
			t.Fatalf("expected RESTIC_* unset, got %q", dump)
		}
	} else {
		if !strings.Contains(dump, "REPO=[]") || !strings.Contains(dump, "PWFILE=[]") {
			t.Fatalf("expected RESTIC_* unset, got %q", dump)
		}
	}
}

func TestSyncMissingFileAndTimeout(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	missing := filepath.Join(dir, "missing.db")
	const secretPass = "DoNotLeakThisPass42"
	pwFile := filepath.Join(dir, "pw.txt")
	if err := os.WriteFile(pwFile, []byte(secretPass), 0o600); err != nil {
		t.Fatal(err)
	}

	// Command that exits non-zero when FACTORY_BACKUP_FILE does not exist.
	cmdStr := `if not exist "%FACTORY_BACKUP_FILE%" exit /b 2`
	if runtime.GOOS != "windows" {
		cmdStr = `test -f "$FACTORY_BACKUP_FILE" || exit 2`
	}
	cfg := config.Config{
		Extras: map[string]string{
			"BACKUP_SYNC_CMD":      cmdStr,
			"RESTIC_REPOSITORY":    filepath.Join(dir, "repo"),
			"RESTIC_PASSWORD_FILE": pwFile,
		},
	}
	ran, err := Sync(ctx, cfg, missing)
	if !ran || err == nil {
		t.Fatalf("expected failure for missing backup file: ran=%v err=%v", ran, err)
	}
	if strings.Contains(err.Error(), secretPass) {
		t.Fatalf("error leaked password text: %q", err.Error())
	}

	// Timeout error handling.
	src := filepath.Join(dir, "factory_20261225_120002.db")
	if err := os.WriteFile(src, []byte("ok"), 0o600); err != nil {
		t.Fatal(err)
	}
	slowCmd := `ping -n 5 127.0.0.1 > nul`
	if runtime.GOOS != "windows" {
		slowCmd = `sleep 5`
	}
	tCtx, cancel := context.WithTimeout(ctx, 150*time.Millisecond)
	defer cancel()
	cfg.Extras["BACKUP_SYNC_CMD"] = slowCmd
	if _, err := Sync(tCtx, cfg, src); err == nil {
		t.Fatal("expected timeout error from Sync")
	}
}

// The shell starts restic as a grandchild. A timeout must end it as well: it may not hold the output
// pipe, and it may not go on uploading after Sync has returned.
func TestSyncTimeoutKillsGrandchildren(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("cmd.exe chain")
	}
	dir := t.TempDir()
	src, late := filepath.Join(dir, "factory_20261225_120003.db"), filepath.Join(dir, "late.txt")
	if err := os.WriteFile(src, []byte("ok"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{Extras: map[string]string{
		"BACKUP_SYNC_CMD": `cmd /C "ping -n 4 127.0.0.1 > nul & echo late > late.txt"`}}
	ctx, cancel := context.WithTimeout(context.Background(), 400*time.Millisecond)
	defer cancel()
	start := time.Now()
	if _, err := Sync(ctx, cfg, src); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected the deadline, got %v", err)
	}
	if spent := time.Since(start); spent > 2*time.Second {
		t.Fatalf("Sync waited for the grandchild: %s", spent)
	}
	time.Sleep(3500 * time.Millisecond)
	if _, err := os.Stat(late); err == nil {
		t.Fatal("the grandchild kept running after the timeout")
	}
}

func TestRestoreSnapshotQuickCheck(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	s, err := db.Open(filepath.Join(root, "data", "factory.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err := s.Writer().Exec("CREATE TABLE items(id INTEGER PRIMARY KEY, name TEXT); INSERT INTO items(name) VALUES ('ok-row')"); err != nil {
		t.Fatal(err)
	}

	snapPath, err := Create(ctx, s, root, 5)
	if err != nil {
		t.Fatalf("backup.Create failed: %v", err)
	}

	// Simulate restoring the VACUUM INTO snapshot into a fresh directory.
	restoreDir := t.TempDir()
	restoredDB := filepath.Join(restoreDir, filepath.Base(snapPath))
	in, err := os.Open(snapPath)
	if err != nil {
		t.Fatal(err)
	}
	out, err := os.Create(restoredDB)
	if err != nil {
		_ = in.Close()
		t.Fatal(err)
	}
	_, copyErr := io.Copy(out, in)
	closeErr := out.Close()
	_ = in.Close()
	if copyErr != nil || closeErr != nil {
		t.Fatalf("copy failed: %v %v", copyErr, closeErr)
	}

	// Verify restored snapshot integrity via PRAGMA quick_check.
	checkDB, err := sql.Open("sqlite", "file:"+filepath.ToSlash(restoredDB)+"?mode=ro&immutable=1")
	if err != nil {
		t.Fatal(err)
	}
	defer checkDB.Close()
	var result string
	if err := checkDB.QueryRowContext(ctx, "PRAGMA quick_check").Scan(&result); err != nil {
		t.Fatalf("quick_check failed: %v", err)
	}
	if result != "ok" {
		t.Fatalf("expected quick_check ok, got %q", result)
	}
	var name string
	if err := checkDB.QueryRowContext(ctx, "SELECT name FROM items WHERE id=1").Scan(&name); err != nil || name != "ok-row" {
		t.Fatalf("unexpected restored data: %q err=%v", name, err)
	}

	// Confirm verify rejects a corrupted snapshot file.
	corrupt := filepath.Join(t.TempDir(), "factory_20261225_120099.db")
	if err := os.WriteFile(corrupt, []byte("not-a-sqlite-database"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := verify(ctx, corrupt); err == nil {
		t.Fatal("expected verify to fail on corrupted database")
	}
}
