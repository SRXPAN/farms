package db

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestRestoreFromSnapshot(t *testing.T) {
	root := t.TempDir()
	store, err := Open(filepath.Join(root, "factory.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer func() { _ = store.Close() }()

	ctx := context.Background()
	if err := store.MigrateDir(ctx, filepath.Join("..", "..", "migrations")); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	orig, err := store.CreateBrand(ctx, Brand{ID: "br_orig", Slug: "origbrand", Name: "OrigBrand", Niche: "tech", Language: "en-US", MarketCountry: "US", Status: "ACTIVE"}, now)
	if err != nil {
		t.Fatalf("create orig brand: %v", err)
	}

	snapPath := filepath.Join(root, "backups", "factory_20260101_000000.db")
	if err := os.MkdirAll(filepath.Dir(snapPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Writer().ExecContext(ctx, `VACUUM INTO ?`, snapPath); err != nil {
		t.Fatalf("vacuum snapshot: %v", err)
	}

	if _, err := store.CreateBrand(ctx, Brand{ID: "br_extra", Slug: "extrabrand", Name: "ExtraBrand", Niche: "tech", Language: "de-DE", MarketCountry: "DE", Status: "ACTIVE"}, now); err != nil {
		t.Fatalf("create extra brand: %v", err)
	}
	if _, err := store.RestoreFromSnapshot(ctx, snapPath); err != nil {
		t.Fatalf("RestoreFromSnapshot: %v", err)
	}

	brands, err := store.ListBrands(ctx)
	if err != nil {
		t.Fatalf("ListBrands: %v", err)
	}
	if len(brands) != 1 || brands[0].ID != orig.ID {
		t.Fatalf("expected only %s after restore, got %+v", orig.ID, brands)
	}

	corrupt := filepath.Join(root, "backups", "bad.db")
	if err := os.WriteFile(corrupt, []byte("not-a-sqlite-db"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := store.RestoreFromSnapshot(ctx, corrupt); err == nil {
		t.Fatal("expected corrupt snapshot to fail restore")
	}
}
