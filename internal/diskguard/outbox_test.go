package diskguard

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"testing/fstest"
	"time"

	"farms/internal/config"
	"farms/internal/db"
	"farms/migrations"
)

func TestCleanupBeforeWorkbenchUpgrade(t *testing.T) {
	root := t.TempDir()
	ctx := context.Background()
	s, err := db.Open(filepath.Join(root, "data", "factory.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	old := fstest.MapFS{}
	for _, name := range []string{"0001_init.sql", "0002_topics.sql"} {
		data, err := migrations.FS.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		old[name] = &fstest.MapFile{Data: data}
	}
	if err = s.MigrateFS(ctx, old); err != nil {
		t.Fatal(err)
	}
	if _, err = Cleanup(ctx, s, root, filepath.Join(root, "data", "factory.lock"), config.Config{}, true); err != nil {
		t.Fatal(err)
	}
	var applied int
	if err = s.Reader().QueryRow("SELECT count(*) FROM schema_migrations").Scan(&applied); err != nil || applied != 2 {
		t.Fatal(applied, err)
	}
}

func TestPublishedRetention(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	s, err := db.Open(filepath.Join(root, "data", "factory.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err = s.MigrateFS(ctx, migrations.FS); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	old := now.AddDate(0, 0, -10)
	b, err := s.CreateBrand(ctx, db.Brand{Slug: "test", Name: "B", Niche: "n", Language: "en-US", MarketCountry: "US", TargetTimezone: "UTC"}, old)
	if err != nil {
		t.Fatal(err)
	}
	a, err := s.CreateAccount(ctx, db.PlatformAccount{BrandID: b.ID, Platform: "youtube", Handle: "@test"}, old)
	if err != nil {
		t.Fatal(err)
	}
	src, _, err := s.AddOrGetSource(ctx, "https://youtu.be/dQw4w9WgXcQ", old)
	if err != nil {
		t.Fatal(err)
	}
	clip, _, err := s.CreateOrGetClip(ctx, db.SourceClip{SourceID: src.ID, StartMs: 0, EndMs: 20000, RecipeID: "r"}, old)
	if err != nil {
		t.Fatal(err)
	}
	v, _, err := s.CreateOrGetVariant(ctx, db.Variant{ClipID: clip.ID, BrandID: b.ID, RecipeID: "r", Language: "en-US"}, old)
	if err != nil {
		t.Fatal(err)
	}
	pub, _, err := s.CreateOrGetPublication(ctx, db.Publication{VariantID: v.ID, AccountID: a.ID, Platform: "youtube", ScheduledAt: db.FormatTime(old)}, old)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.MarkPublicationExported(ctx, pub.ID, old); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, "outbox", old.Format("2006-01-02"), a.ID, pub.ID)
	if err = os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, "video.mp4"), []byte("test"), 0600); err != nil {
		t.Fatal(err)
	}
	check := func(dry bool, want int) {
		t.Helper()
		report, err := Cleanup(ctx, s, root, filepath.Join(root, "data", "factory.lock"), config.Config{OutboxRetentionDays: 7}, dry)
		if err != nil || report.Packages != want {
			t.Fatal(report, err)
		}
		_, err = os.Stat(dir)
		if os.IsNotExist(err) != (want > 0 && !dry) {
			t.Fatal("unexpected package removal", err)
		}
	}
	check(false, 0)
	if err = s.ConfirmPublication(ctx, pub.ID, "https://youtube.com/shorts/abc12345678", now); err != nil {
		t.Fatal(err)
	}
	check(false, 0)
	if _, err = s.Writer().Exec("UPDATE publications SET published_at=? WHERE id=?", db.FormatTime(old), pub.ID); err != nil {
		t.Fatal(err)
	}
	check(true, 1)
	if _, err = s.Writer().Exec("UPDATE platform_accounts SET publish_mode='camoufox'"); err != nil {
		t.Fatal(err)
	}
	check(false, 0)
	if _, err = s.Writer().Exec("UPDATE platform_accounts SET publish_mode='manual_outbox'"); err != nil {
		t.Fatal(err)
	}
	check(false, 1)
}
