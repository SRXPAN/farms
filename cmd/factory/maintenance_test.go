package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCleanupPreviewAndBackup(t *testing.T) {
	root := t.TempDir()
	t.Setenv("TELEGRAM_BOT_TOKEN", "")
	if err := os.WriteFile(filepath.Join(root, ".env"), []byte("HARDWARE_DEVICE=cpu\n"), 0600); err != nil {
		t.Fatal(err)
	}
	store, _, err := openMigratedStore(context.Background(), root, "", false)
	if err != nil {
		t.Fatal(err)
	}
	store.Close()
	if err = os.Mkdir(filepath.Join(root, "temp"), 0700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(root, "temp", "orphan.part")
	if err = os.WriteFile(file, []byte("test"), 0600); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-48 * time.Hour)
	if err = os.Chtimes(file, old, old); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if run([]string{"cleanup", "--root", root, "--dry-run"}, &out, &out, testLogger()) != 0 || !strings.Contains(out.String(), "DRY RUN") {
		t.Fatal(out.String())
	}
	if _, err = os.Stat(file); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if run([]string{"backup", "--root", root}, &out, &out, testLogger()) != 0 {
		t.Fatal(out.String())
	}
	if _, err = os.Stat(strings.TrimSpace(out.String())); err != nil {
		t.Fatal(err)
	}
}
