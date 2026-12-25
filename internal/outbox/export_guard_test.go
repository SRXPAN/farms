package outbox

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"farms/internal/db"
	"farms/migrations"
)

// Manual export runs the same channel guard: a banned channel's package waits, a video in another
// language goes to review, neither counts as a failure, and a dry run writes nothing.
func TestExportDueSkipsGuardedPackages(t *testing.T) {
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
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	at := db.FormatTime(now.Add(-time.Hour))
	for _, q := range []string{
		`INSERT INTO brands(id,slug,name,niche,language,market_country,created_at,updated_at) VALUES('b1','b1','B1','tech','en-US','US',?1,?1)`,
		`INSERT INTO platform_accounts(id,brand_id,platform,handle,execution_mode,account_status,created_at,updated_at)
 VALUES('acc_ok','b1','youtube','@ok','manual_outbox','ACTIVE',?1,?1),('acc_ban','b1','tiktok','@ban','manual_outbox','BANNED',?1,?1)`,
		`INSERT INTO sources(id,url,origin_platform,external_id,status,created_at,updated_at) VALUES('src1','https://yt/1','youtube','e1','CLIPPED',?1,?1)`,
		`INSERT INTO source_clips(id,source_id,start_ms,end_ms,recipe_id,status,created_at,updated_at)
 VALUES('clip1','src1',0,30000,'r','READY',?1,?1),('clip2','src1',40000,70000,'r','READY',?1,?1)`,
		`INSERT INTO variants(id,clip_id,brand_id,recipe_id,language,status,created_at,updated_at)
 VALUES('var_en','clip1','b1','r','en-US','READY',?1,?1),('var_de','clip2','b1','r','de-DE','READY',?1,?1)`,
		`INSERT INTO publications(id,variant_id,account_id,platform,scheduled_at,status,created_at,updated_at)
 VALUES('pub_ban','var_en','acc_ban','tiktok',?1,'SCHEDULED',?1,?1),('pub_lang','var_de','acc_ok','youtube',?1,'SCHEDULED',?1,?1)`,
	} {
		if _, err := s.Writer().Exec(q, at); err != nil {
			t.Fatal(err)
		}
	}
	state := func() (ban, lang string, events int) {
		t.Helper()
		if err := s.Reader().QueryRow(`SELECT (SELECT status FROM publications WHERE id='pub_ban'),
 (SELECT status FROM publications WHERE id='pub_lang'), (SELECT count(*) FROM channel_events)`).Scan(&ban, &lang, &events); err != nil {
			t.Fatal(err)
		}
		return ban, lang, events
	}
	clock := func() time.Time { return now }
	res, err := ExportDue(ctx, s, root, true, clock, nil)
	if ban, lang, events := state(); err != nil || res.Held != 2 || res.Failed != 0 || res.Exported != 0 ||
		ban != "SCHEDULED" || lang != "SCHEDULED" || events != 0 {
		t.Fatal("dry run", res, err, ban, lang, events)
	}
	res, err = ExportDue(ctx, s, root, false, clock, nil)
	if ban, lang, events := state(); err != nil || res.Held != 2 || res.Failed != 0 || res.Exported != 0 ||
		ban != "SCHEDULED" || lang != "ACTION_REQUIRED" || events != 2 {
		t.Fatal("real pass", res, err, ban, lang, events)
	}
}
