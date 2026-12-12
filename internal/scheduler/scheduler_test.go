package scheduler

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"farms/internal/config"
	"farms/internal/db"
	"farms/internal/pipeline"
	"farms/migrations"
)

func TestDisabledAndContention(t *testing.T) {
	for _, key := range []string{"AUTOPILOT_ENABLED", "AUTOPILOT_TICK_SEC", "SHADOWBAN_MIN_VIEWS"} {
		t.Setenv(key, "")
	}
	g, err := (config.Config{}).Growth()
	if err != nil || g.Enabled || g.MinViews != 50 || g.Tick != 5*time.Minute {
		t.Fatal(g, err)
	}
	root := t.TempDir()
	s, e := db.Open(filepath.Join(root, "data", "factory.db"))
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err = s.MigrateFS(ctx, migrations.FS); err != nil {
		t.Fatal(err)
	}
	o := pipeline.PassOptions{Store: s, Root: root, LockPath: filepath.Join(root, "data", "factory.lock")}
	l := New(o, g, nil)
	lock, e := db.AcquireDaemonLock(o.LockPath)
	if e != nil {
		t.Fatal(e)
	}
	l.cycle(ctx)
	lock.Release()
	done := make(chan struct{})
	go func() { defer close(done); l.Run(ctx) }()
	l.Set(true)
	l.Set(false)
	cancel()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("did not stop")
	}
}
