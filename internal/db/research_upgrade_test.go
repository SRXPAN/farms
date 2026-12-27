package db

import (
	"context"
	"farms/migrations"
	"os"
	"path/filepath"
	"testing"
)

// E1_DB_COPY is an isolated SQLite online backup. Never open the operator's database for writing.
func TestResearchSnapshotUpgrade(t *testing.T) {
	path := os.Getenv("E1_DB_COPY")
	if path == "" {
		t.Skip("requires a local disposable snapshot")
	}
	if filepath.Base(path) != "e1-copy.db" {
		t.Fatal("use a dedicated e1-copy.db")
	}
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	count := func() int {
		var n int
		if err := s.Reader().QueryRow("SELECT count(*) FROM variants").Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	before := count()
	for range 2 {
		if err = s.MigrateFS(context.Background(), migrations.FS); err != nil {
			t.Fatal(err)
		}
	}
	var status string
	if err = s.Reader().QueryRow("PRAGMA integrity_check").Scan(&status); err != nil || status != "ok" || count() != before {
		t.Fatal(err, status)
	}
	var n int
	if err = s.Reader().QueryRow("SELECT count(*) FROM variant_research").Scan(&n); err != nil || n != 0 {
		t.Fatal(n, err)
	}
}
