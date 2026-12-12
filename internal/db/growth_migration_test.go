package db_test

import (
	"context"
	"path/filepath"
	"testing"
	"testing/fstest"
	"time"

	"farms/internal/backup"
	"farms/internal/db"
	"farms/migrations"
)

func TestUpgradeGrowthSnapshot(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	old := fstest.MapFS{}
	for _, name := range []string{"0001_init.sql", "0002_topics.sql", "0003_publisher.sql"} {
		raw, e := migrations.FS.ReadFile(name)
		if e != nil {
			t.Fatal(e)
		}
		old[name] = &fstest.MapFile{Data: raw}
	}
	s, e := db.Open(filepath.Join(root, "data", "factory.db"))
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	if e = s.MigrateFS(ctx, old); e != nil {
		t.Fatal(e)
	}
	b, e := s.CreateBrand(ctx, db.Brand{Name: "B", Slug: "test", MarketCountry: "US", TargetTimezone: "UTC", Language: "en-US", Niche: "n"}, time.Now())
	if e != nil {
		t.Fatal(e)
	}
	topic, e := s.CreateTopic(ctx, b.ID, "snapshot", nil, time.Now())
	if e != nil {
		t.Fatal(e)
	}
	path, e := backup.Create(ctx, s, root, 14)
	if e != nil {
		t.Fatal(e)
	}
	copyDB, e := db.Open(path)
	if e != nil {
		t.Fatal(e)
	}
	defer copyDB.Close()
	for range 2 {
		if e = copyDB.MigrateFS(ctx, migrations.FS); e != nil {
			t.Fatal(e)
		}
	}
	var minShots, on, posts int
	if e = copyDB.Reader().QueryRow("SELECT min_clean_shots,autopilot_enabled,posts_per_day FROM topics WHERE id=?", topic.ID).Scan(&minShots, &on, &posts); e != nil || on != 0 || minShots != 8 || posts != 1 {
		t.Fatal(e, minShots, on, posts)
	}
	var n int
	if e = copyDB.Reader().QueryRow("SELECT count(*) FROM pragma_foreign_key_check").Scan(&n); e != nil || n != 0 {
		t.Fatal(e, n)
	}
	if e = s.Reader().QueryRow("SELECT count(*) FROM schema_migrations").Scan(&n); e != nil || n != 3 {
		t.Fatal(e, n)
	}
}
