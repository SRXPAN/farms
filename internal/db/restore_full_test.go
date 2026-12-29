package db

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"farms/migrations"
)

// content reads every row of every table in a form two databases can be compared in.
func content(t *testing.T, s *Store) map[string]string {
	t.Helper()
	conn, err := s.Reader().Conn(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	tables, _, err := listSchemaTables(t.Context(), conn, "main")
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, name := range tables {
		_, cols, err := tableColumns(t.Context(), conn, "main", name)
		if err != nil {
			t.Fatal(err)
		}
		var text string
		if err := conn.QueryRowContext(t.Context(), `SELECT coalesce(group_concat(r,char(10)),'') FROM (SELECT quote("`+strings.Join(cols, `")||'|'||quote("`)+`") r FROM "`+name+`" ORDER BY 1)`).Scan(&text); err != nil {
			t.Fatal(name, err)
		}
		out[name] = text
	}
	return out
}

// A copy with posts, taken by an older version, returns as it was: the queue, the channels and nothing of later work.
func TestRestoreReturnsTheWholeFarm(t *testing.T) {
	old := fstest.MapFS{}
	names, _ := migrations.FS.ReadDir(".")
	for _, f := range names {
		if f.Name() < "0045" {
			raw, _ := migrations.FS.ReadFile(f.Name())
			old[f.Name()] = &fstest.MapFile{Data: raw}
		}
	}
	dir := t.TempDir()
	s, err := Open(filepath.Join(dir, "data", "factory.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.MigrateFS(t.Context(), old); err != nil {
		t.Fatal(err)
	}
	ts := FormatTime(time.Now())
	if _, err := s.CreateBrand(t.Context(), Brand{ID: "br_a", Slug: "a", Name: "A", Niche: "x", Language: "en-US", MarketCountry: "US", Status: "ACTIVE"}, time.Now()); err != nil {
		t.Fatal(err)
	}
	seedDelivery(t, s, "br_a")
	topic, err := s.CreateTopic(t.Context(), "br_a", "Queue", nil, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	for _, status := range []string{"SCHEDULED", "PUBLISHED"} {
		v, err := s.CreateTopicVideo(t.Context(), topic, "Hook", storyJSON, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		addPost(t, s, "pub_"+strings.ToLower(status), v.ID, status)
	}
	// The hour is ahead: a post that could already be online is another test, TestRestoreHoldsPostsThatMayBeOnline.
	execSeed(t, s, `UPDATE publications SET scheduled_at=? WHERE status='SCHEDULED'`, FormatTime(time.Now().Add(24*time.Hour)))
	snap := filepath.Join(dir, "backups", "factory_20260101_000000.db")
	if err := os.MkdirAll(filepath.Dir(snap), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Writer().Exec("VACUUM INTO ?", filepath.ToSlash(snap)); err != nil {
		t.Fatal(err)
	}
	if err := s.MigrateFS(t.Context(), migrations.FS); err != nil {
		t.Fatal(err)
	}
	want := content(t, s)
	if want["publications"] == "" || want["publication_make"] == "" {
		t.Fatal("the copy must hold a queue")
	}
	// Later work of a newer version, with a table the copy does not know.
	execSeed(t, s, `UPDATE publications SET status='CANCELLED',updated_at=?`, ts)
	if _, err := s.CreateBrand(t.Context(), Brand{ID: "br_b", Slug: "b", Name: "B", Niche: "x", Language: "de-DE", MarketCountry: "DE", Status: "ACTIVE"}, time.Now()); err != nil {
		t.Fatal(err)
	}
	execSeed(t, s, `INSERT INTO cloud_orders(id,brand_id,character,name,look,created_at,updated_at) SELECT 'art_1','br_b','c','n','l',?,?`, ts, ts)

	if _, err := s.RestoreFromSnapshot(t.Context(), snap); err != nil {
		t.Fatal(err)
	}
	got := content(t, s)
	// One thing is new on purpose: the farm waits for a person, see TestRestoreSwitchesTheAutopilotOff.
	var state string
	if err := s.Reader().QueryRow(`SELECT group_concat(key||'='||value,' ') FROM (SELECT * FROM runtime_state ORDER BY key)`).Scan(&state); err != nil || state != "autopilot_enabled=false restored_queue=true" {
		t.Errorf("state after the restore: %q %v", state, err)
	}
	delete(want, "runtime_state")
	for name := range want {
		if got[name] != want[name] {
			t.Errorf("%s:\n got %s\nwant %s", name, got[name], want[name])
		}
	}
	var n int
	if err := s.Reader().QueryRow(`SELECT count(*) FROM sqlite_master WHERE type='trigger'`).Scan(&n); err != nil || n < 15 {
		t.Fatal("triggers are gone", n, err)
	}
	if rows, err := s.Reader().Query(`PRAGMA foreign_key_check`); err != nil || rows.Next() {
		t.Fatal("loose records", err)
	} else {
		_ = rows.Close()
	}
}
