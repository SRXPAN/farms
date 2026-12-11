package backup

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"
	"time"

	"farms/internal/db"
)

func TestOnlineWALRotation(t *testing.T) {
	root := t.TempDir()
	s, err := db.Open(filepath.Join(root, "data", "factory.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := context.Background()
	if _, err = s.Writer().Exec("CREATE TABLE sample(id INTEGER); INSERT INTO sample VALUES(42)"); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, "backups")
	if err = os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	old := "factory_20200101_010101.db"
	for _, name := range []string{old, "factory_20200102_010101.db", "manual.db", "factory_99999999_999999.db"} {
		if err = os.WriteFile(filepath.Join(dir, name), []byte("keep"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	tx, err := s.Reader().BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	var n int
	if err = tx.QueryRow("select id from sample").Scan(&n); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Writer().Exec("INSERT INTO sample VALUES(43)"); err != nil {
		t.Fatal(err)
	}
	dest, err := Create(ctx, s, root, 2)
	if err != nil {
		t.Fatal(err)
	}
	copyDB, err := sql.Open("sqlite", "file:"+filepath.ToSlash(dest)+"?mode=ro&immutable=1")
	if err != nil {
		t.Fatal(err)
	}
	defer copyDB.Close()
	if err = copyDB.QueryRow("SELECT sum(id) FROM sample").Scan(&n); err != nil || n != 85 {
		t.Fatalf("snapshot: %d %v", n, err)
	}
	if _, err = os.Stat(filepath.Join(dir, old)); !os.IsNotExist(err) {
		t.Fatal("old copy retained")
	}
	files, _ := os.ReadDir(dir)
	if len(files) != 4 {
		t.Fatalf("unexpected files %v", files)
	}
	last, err := Latest(root)
	if err != nil || time.Since(last) > time.Minute {
		t.Fatal(last, err)
	}
}
