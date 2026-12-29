package db

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"testing/fstest"
	"time"
)

func TestMigration0049OnCopyOf0048AndCRUD(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "upgrade_0048.db")
	store, err := Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	migDir := filepath.Join("..", "..", "migrations")
	entries, err := os.ReadDir(migDir)
	if err != nil {
		t.Fatal(err)
	}
	fs0048 := fstest.MapFS{}
	fs0049 := fstest.MapFS{}
	for _, e := range entries {
		if e.IsDir() || filepath.Ext(e.Name()) != ".sql" {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(migDir, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		fs0049[e.Name()] = &fstest.MapFile{Data: raw}
		if e.Name() != "0049_ux_exports_and_review.sql" {
			fs0048[e.Name()] = &fstest.MapFile{Data: raw}
		}
	}

	if err := store.MigrateFS(ctx, fs0048); err != nil {
		t.Fatalf("migrate 0001..0048: %v", err)
	}
	// Seed a brand on 0048 to confirm data survives upgrade.
	b, err := store.CreateNamedBrand(ctx, Brand{
		Name: "Legacy 0048", Niche: "niche", Language: "uk-UA", MarketCountry: "UA", TargetTimezone: "Europe/Kyiv", TemplateID: "default",
	}, time.Now())
	if err != nil {
		t.Fatal(err)
	}

	if err := store.MigrateFS(ctx, fs0049); err != nil {
		t.Fatalf("migrate 0049 on top of 0048: %v", err)
	}

	var check string
	if err := store.reader.QueryRowContext(ctx, "PRAGMA integrity_check").Scan(&check); err != nil || check != "ok" {
		t.Fatalf("integrity_check: err=%v res=%q", err, check)
	}
	rows, err := store.reader.QueryContext(ctx, "PRAGMA foreign_key_check")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	if rows.Next() {
		t.Fatal("foreign_key_check reported violations after 0049")
	}

	// Verify export history persists multiple variants independently.
	if err := store.SaveVariantExport(ctx, VariantExport{
		VariantID: "var_one", BrandID: b.ID, Revision: "v1",
		SavedPath: `C:\test\one.mp4`, FolderPath: `C:\test`, MP4SHA256: "abc", FilesJSON: "[]",
	}); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveVariantExport(ctx, VariantExport{
		VariantID: "var_two", BrandID: b.ID, Revision: "v1",
		SavedPath: `C:\test\two.mp4`, FolderPath: `C:\test`, MP4SHA256: "def", FilesJSON: "[]",
	}); err != nil {
		t.Fatal(err)
	}
	list, err := store.ListVariantExports(ctx, b.ID)
	if err != nil || len(list) != 2 {
		t.Fatalf("expected 2 exports preserved independently, got %d err=%v", len(list), err)
	}

	// Verify review notes scoped to brand+variant+revision.
	if err := store.SaveReviewNoteOver(ctx, VariantReviewNote{
		BrandID: b.ID, VariantID: "var_one", Revision: "r1",
		CuesJSON: `[{"start":0,"end":2,"text":"Привіт"}]`, BookmarksJSON: `[0]`, ChecksJSON: `[true,false,true]`, UpdatedAt: "2026-12-29T00:00:00Z",
	}, ""); err != nil {
		t.Fatal(err)
	}
	got, ok, err := store.GetVariantReviewNote(ctx, b.ID, "var_one", "r1")
	if err != nil || !ok || got.BookmarksJSON != "[0]" {
		t.Fatalf("review note roundtrip failed: ok=%v err=%v note=%+v", ok, err, got)
	}
}
