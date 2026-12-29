package outbox

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"farms/internal/db"
	"farms/migrations"
)

// The folder and the row of the base always speak of one time, also when a person moves the post during the export or the
// program is cut off between the two.
func TestTheFolderFollowsThePlan(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	s, err := db.Open(filepath.Join(root, "data", "factory.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	if err = s.MigrateFS(ctx, migrations.FS); err != nil {
		t.Fatal(err)
	}
	film := filepath.Join(root, "temp", "film", "video.mp4")
	if err := os.MkdirAll(filepath.Dir(film), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(film, []byte("film"), 0o600); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	const first, second = "2026-12-20T11:00:00.000Z", "2026-12-22T09:00:00.000Z"
	for _, q := range []string{
		`INSERT INTO brands(id,slug,name,niche,language,market_country,target_timezone,created_at,updated_at) VALUES('b1','b1','B1','tech','en-US','US','UTC',?1,?1)`,
		`INSERT INTO platform_accounts(id,brand_id,platform,handle,execution_mode,account_status,created_at,updated_at) VALUES('acc','b1','youtube','@ok','manual_outbox','ACTIVE',?1,?1)`,
		`INSERT INTO sources(id,url,origin_platform,external_id,status,created_at,updated_at) VALUES('src1','https://yt/1','youtube','e1','CLIPPED',?1,?1)`,
		`INSERT INTO source_clips(id,source_id,start_ms,end_ms,recipe_id,status,created_at,updated_at) VALUES('clip1','src1',0,30000,'r','READY',?1,?1)`,
		`INSERT INTO variants(id,clip_id,brand_id,recipe_id,language,status,created_at,updated_at) VALUES('v1','clip1','b1','r','en-US','READY',?1,?1)`,
		`INSERT INTO publications(id,variant_id,account_id,platform,scheduled_at,status,created_at,updated_at) VALUES('p1','v1','acc','youtube',?1,'SCHEDULED',?1,?1)`,
	} {
		if _, err := s.Writer().Exec(q, first); err != nil {
			t.Fatal(err)
		}
	}
	set := func(q string, args ...any) {
		t.Helper()
		if _, err := s.Writer().Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	set("UPDATE variants SET video_path=?", film)
	folder := func(day string) string { return filepath.Join(root, "outbox", day, "acc", "p1") }
	check := func(status, day, at string) {
		t.Helper()
		var got string
		if err := s.Reader().QueryRow("SELECT status FROM publications").Scan(&got); err != nil || got != status {
			t.Fatalf("%s, треба %s %v", got, status, err)
		}
		found, _ := filepath.Glob(filepath.Join(root, "outbox", "*", "acc", "p1"))
		if day == "" {
			if len(found) != 0 {
				t.Fatal("a folder of the old plan is left", found)
			}
			return
		}
		raw, err := os.ReadFile(filepath.Join(folder(day), "meta.json"))
		var meta PackageMeta
		if err != nil || json.Unmarshal(raw, &meta) != nil || len(found) != 1 || meta.ScheduledAtUTC != at {
			t.Fatal(found, meta.ScheduledAtUTC, err)
		}
	}

	// The clock is read right before the row is saved: the folder is ready, and the person moves the post.
	moved := false
	res, err := ExportDue(ctx, s, root, false, func() time.Time {
		if _, err := os.Stat(filepath.Join(folder("2026-12-20"), "video.mp4")); err == nil && !moved {
			moved = true
			set("UPDATE publications SET scheduled_at=?", second)
		}
		return now
	}, nil)
	if err != nil || !moved || res.Exported != 0 || res.Held != 1 || res.Failed != 0 {
		t.Fatal(res, err)
	}
	check("SCHEDULED", "", "")

	set("UPDATE publications SET scheduled_at=?", first)
	if res, err = ExportDue(ctx, s, root, false, func() time.Time { return now }, nil); err != nil || res.Exported != 1 {
		t.Fatal(res, err)
	}
	check("EXPORTED", "2026-12-20", first)

	// The folder has moved, the power goes off, the base keeps the old time.
	pubs, err := s.ListOutboxPublications(ctx, "EXPORTED")
	if err != nil || len(pubs) != 1 {
		t.Fatal(pubs, err)
	}
	if err := Move(root, pubs[0], second); err != nil {
		t.Fatal(err)
	}
	check("EXPORTED", "2026-12-22", second)
	if err := Recover(ctx, s, root); err != nil {
		t.Fatal(err)
	}
	check("EXPORTED", "2026-12-20", first)

	// A folder that a person took away is not an error.
	if err := os.RemoveAll(folder("2026-12-20")); err != nil {
		t.Fatal(err)
	}
	if err := Recover(ctx, s, root); err != nil {
		t.Fatal(err)
	}
}
