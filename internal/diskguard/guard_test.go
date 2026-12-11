package diskguard

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"farms/internal/config"
	"farms/internal/db"
	"farms/migrations"
)

func TestGuard(t *testing.T) {
	root := t.TempDir()
	path := func(rel string) string { return filepath.Join(root, rel) }
	ctx := context.Background()
	s, err := db.Open(path("data/factory.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err = s.MigrateFS(ctx, migrations.FS); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	old := now.AddDate(0, 0, -10)
	src, _, err := s.AddOrGetSource(ctx, "https://youtu.be/dQw4w9WgXcQ", now)
	if err != nil {
		t.Fatal(err)
	}
	protected := []string{"temp/" + src.ID + "/video.mp4", "temp/" + src.ID + "/x.part", "data/assets/topics/x/video.mp4", "backups/old.db", "temp/fresh.part", "data/cache/transcript.json", "data/cache/" + src.ID + "/test.part"}
	expired := []string{"temp/orphan/video.mp4", "temp/x.part", "temp/x.part.json", "data/cache/old.part"}
	for _, file := range append(protected, expired...) {
		if err = os.MkdirAll(filepath.Dir(path(file)), 0700); err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(path(file), []byte("test"), 0600); err != nil {
			t.Fatal(err)
		}
		if file != "temp/fresh.part" {
			if err = os.Chtimes(path(file), old, old); err != nil {
				t.Fatal(err)
			}
		}
	}
	cfg := config.Config{DiskMinFreeGB: 1000000000, OutboxRetentionDays: 7}
	l := path("data/factory.lock")
	r, err := Cleanup(ctx, s, root, l, cfg, true)
	if err != nil || r.Files != len(expired) || !r.Blocked {
		t.Fatal(r, err)
	}
	for _, name := range expired {
		if _, err = os.Stat(path(name)); err != nil {
			t.Fatal(err)
		}
	}
	lock, err := db.AcquireDaemonLock(l)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Release()
	if _, err = Cleanup(ctx, s, root, l, cfg, false); !errors.Is(err, db.ErrDaemonAlreadyRunning) {
		t.Fatal("ignored active lock", err)
	}
	if err = EnsureLocked(ctx, s, root, cfg); err == nil {
		t.Fatal("low disk not blocked")
	}
	for _, name := range expired {
		if _, err = os.Stat(path(name)); !os.IsNotExist(err) {
			t.Fatal(name, err)
		}
	}
	for _, name := range append(protected, "data/factory.db") {
		if _, err = os.Stat(path(name)); err != nil {
			t.Fatal(err)
		}
	}
}
