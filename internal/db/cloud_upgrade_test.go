package db

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"farms/internal/cloudart"
	"farms/migrations"
)

// R6_DB_COPY is an isolated SQLite online backup of a working farm. The migration only adds, nothing of the owner changes.
func TestCloudSnapshotUpgrade(t *testing.T) {
	path := os.Getenv("R6_DB_COPY")
	if path == "" {
		t.Skip("requires a local disposable snapshot")
	}
	if filepath.Base(path) != "r6-copy.db" {
		t.Fatal("use a dedicated r6-copy.db")
	}
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	count := func(table string) (n int) {
		if err := s.Reader().QueryRow("SELECT count(*) FROM " + table).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	kept := map[string]int{"brands": 0, "topics": 0, "variants": 0, "publications": 0, "art_library": 0}
	for table := range kept {
		kept[table] = count(table)
	}
	for range 2 {
		if err = s.MigrateFS(t.Context(), migrations.FS); err != nil {
			t.Fatal(err)
		}
	}
	var brand, status string
	if s.Reader().QueryRow("SELECT id FROM brands LIMIT 1").Scan(&brand) == nil {
		o := cloudart.Order{ID: "art_00000000beef", Brand: brand, Character: "drawn_beef", Name: "Проба", Look: "a small robot"}
		if err = s.CloudDraft(t.Context(), o, time.Now()); err != nil {
			t.Fatal(err)
		}
		if err = s.CloudDelete(t.Context(), o.ID); err != nil {
			t.Fatal(err)
		}
	}
	for table, n := range kept {
		if count(table) != n {
			t.Fatal(table, n, count(table))
		}
	}
	if err = s.Reader().QueryRow("PRAGMA integrity_check").Scan(&status); err != nil || status != "ok" || count("cloud_orders") != 0 {
		t.Fatal(err, status)
	}
	t.Log(kept)
}
