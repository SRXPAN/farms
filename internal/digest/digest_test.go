package digest

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"farms/internal/config"
	"farms/internal/db"
	"farms/migrations"
)

func farm(t *testing.T, now time.Time) (*db.Store, string) {
	t.Helper()
	root := t.TempDir()
	s, err := db.Open(filepath.Join(root, "data", "factory.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	if err = s.MigrateFS(context.Background(), migrations.FS); err != nil {
		t.Fatal(err)
	}
	fresh, old := db.FormatTime(now.Add(-2*time.Hour)), db.FormatTime(now.Add(-72*time.Hour))
	for _, q := range []string{
		`INSERT INTO brands(id,slug,name,niche,language,market_country,target_timezone,auto_approve_policy,created_at,updated_at) VALUES('b1','b','B','n','en-US','US','UTC','qc_pass',?2,?2)`,
		`INSERT INTO topics(id,brand_id,query,language,status,autopilot_enabled,auto_approve_policy,created_at,updated_at) VALUES
 ('t1','b1','One','en-US','READY',1,NULL,?2,?2),('t2','b1','Two','en-US','READY',1,'manual',?2,?2),('t3','b1','Off','en-US','READY',0,NULL,?2,?2)`,
		`INSERT INTO platform_accounts(id,brand_id,platform,handle,execution_mode,account_status,health_status,created_at,updated_at) VALUES
 ('acc_ok','b1','youtube','@ok','manual_outbox','ACTIVE','HEALTHY',?2,?2),('acc_low','b1','tiktok','@low','manual_outbox','ACTIVE','COOLDOWN',?2,?2)`,
		`INSERT INTO sources(id,origin_platform,external_id,url,status,created_at,updated_at) VALUES('s1','topic','t1','topic:t1','CLIPPED',?2,?2)`,
		`INSERT INTO source_clips(id,source_id,start_ms,end_ms,recipe_id,status,created_at,updated_at) VALUES('c1','s1',0,1,'r','READY',?2,?2),('c2','s1',1,2,'r','READY',?1,?1),('c3','s1',2,3,'r','READY',?1,?1)`,
		`INSERT INTO variants(id,clip_id,brand_id,recipe_id,language,status,qc_status,qc_report,created_at,updated_at) VALUES
 ('v1','c1','b1','r','en-US','READY','PASSED','{"checked_at":"'||?2||'"}',?2,?1),
 ('v2','c2','b1','r','en-US','READY','PASSED','{"checked_at":"'||?1||'"}',?1,?1),
 ('v3','c3','b1','r','en-US','REVIEW_BUFFER','FAILED','{"checked_at":"'||?1||'"}',?1,?1)`,
		`INSERT INTO publications(id,variant_id,account_id,platform,status,scheduled_at,published_at,created_at,updated_at) VALUES
 ('p1','v1','acc_ok','youtube','PUBLISHED',?2,?2,?2,?2),('p2','v2','acc_ok','youtube','PUBLISHED',?1,?1,?1,?1),
 ('p3','v2','acc_low','tiktok','SCHEDULED',?1,NULL,?1,?1),('p4','v1','acc_low','tiktok','ACTION_REQUIRED',?2,NULL,?2,?2)`,
		`UPDATE publications SET studio_visibility='public' WHERE status='PUBLISHED' AND published_at IN (?1,?2)`,
		`INSERT INTO publication_metrics(publication_id,views,clicks,collected_at) VALUES('p1',1000,3,?2),('p1',1500,5,?1),('p2',40,0,?1)`,
	} {
		if _, err = s.Writer().Exec(q, fresh, old); err != nil {
			t.Fatal(err, q)
		}
	}
	return s, root
}

func TestText(t *testing.T) {
	now := time.Date(2026, 12, 15, 21, 0, 0, 0, time.Local)
	s, root := farm(t, now)
	text, err := Text(context.Background(), s, root, now)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"15.12.2026", "Створено 2", "QC пройшли 1, не пройшли 1", "Опубліковано 1", "у розкладі 1",
		"Перегляди 1540 (+540)", "кліки 5 (+2)", "на паузі 1 з 2 · acc_low", "тем 2, без ручного схвалення 1",
		"на схваленні 1, з помилкою 0, перевірити у Studio 1", "GiB вільно", "бекап немає",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("%q is missing:\n%s", want, text)
		}
	}
}

func TestLoopSendsOncePerDay(t *testing.T) {
	now := time.Date(2026, 12, 15, 20, 59, 0, 0, time.Local)
	s, root := farm(t, now)
	ctx := context.Background()
	var sent []string
	var offline error
	loop := func() Loop { // a new value stands for a restart of the program
		return Loop{Store: s, Root: root, Settings: config.Digest{Quiet: true, Hour: 21}, Now: func() time.Time { return now },
			Send: func(_ context.Context, text string) error {
				if offline == nil {
					sent = append(sent, text)
				}
				return offline
			}}
	}
	next := func() string {
		at, err := loop().Next(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return at.Format("02 15:04")
	}
	if err := loop().Tick(ctx); err != nil || len(sent) != 0 || next() != "15 21:00" {
		t.Fatal("sent before the hour", sent, err)
	}
	now = now.Add(5 * time.Minute)
	offline = errors.New("no network")
	if err := loop().Tick(ctx); err == nil || next() != "15 21:04" {
		t.Fatal("a failed delivery must stay due")
	}
	offline = nil
	for range 3 {
		if err := loop().Tick(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if len(sent) != 1 || next() != "16 21:00" {
		t.Fatal(len(sent), next())
	}
	now = now.AddDate(0, 0, 1)
	if err := loop().Tick(ctx); err != nil || len(sent) != 2 {
		t.Fatal(len(sent), err)
	}
}

// A report that may have arrived is not repeated: neither after a lost answer nor after a crash between sending and marking.
func TestNoSecondReport(t *testing.T) {
	now := time.Date(2026, 12, 15, 21, 5, 0, 0, time.Local)
	ctx := context.Background()
	for name, stopped := range map[string]bool{"без відповіді": false, "аварійна зупинка": true} {
		s, root := farm(t, now)
		sent := 0
		loop := Loop{Store: s, Root: root, Settings: config.Digest{Hour: 21}, Now: func() time.Time { return now },
			Send: func(context.Context, string) error { sent++; return ErrUnsure }}
		if stopped {
			if err := note(ctx, s, "2026-12-15", "sending", now); err != nil {
				t.Fatal(err)
			}
			sent++
		} else if err := loop.Tick(ctx); !errors.Is(err, ErrUnsure) {
			t.Fatal(err)
		}
		for range 3 {
			if err := loop.Tick(ctx); err != nil {
				t.Fatal(name, err)
			}
		}
		at, err := loop.Next(ctx)
		if sent != 1 || err != nil || at.Format("02 15:04") != "16 21:00" || LastTry(ctx, s).State != "unsure" {
			t.Fatal(name, sent, at, err, LastTry(ctx, s))
		}
		loop.Send = func(context.Context, string) error { sent++; return nil }
		now = now.AddDate(0, 0, 1)
		if err := loop.Tick(ctx); err != nil || sent != 2 || LastTry(ctx, s).State != "sent" {
			t.Fatal(name, "наступний день", sent, err)
		}
		now = now.AddDate(0, 0, -1)
	}
}

// The hour belongs to the zone of the owner, and a change of the zone does not bring the report of a day again.
func TestReportFollowsTheZone(t *testing.T) {
	utc := time.Date(2026, 12, 15, 12, 30, 0, 0, time.UTC)
	s, root := farm(t, utc)
	ctx := context.Background()
	var sent []string
	zone := "Asia/Tokyo" // 21:30
	loop := Loop{Store: s, Root: root, Now: func() time.Time { return utc },
		Live: func() (config.Digest, bool) {
			loc, err := time.LoadLocation(zone)
			if err != nil {
				t.Fatal(err)
			}
			return config.Digest{Hour: 21, Loc: loc}, true
		},
		Send: func(_ context.Context, text string) error { sent = append(sent, text); return nil }}
	zone = "Europe/Kyiv" // 14:30
	if err := loop.Tick(ctx); err != nil || len(sent) != 0 {
		t.Fatal(err, sent)
	}
	zone = "Asia/Tokyo"
	if err := loop.Tick(ctx); err != nil || len(sent) != 1 || !strings.Contains(sent[0], "15.12.2026 21:30") {
		t.Fatal(err, sent)
	}
	zone = "Europe/Kyiv"
	utc = utc.Add(7 * time.Hour) // 21:30 of the same day
	if err := loop.Tick(ctx); err != nil || len(sent) != 1 {
		t.Fatal("той самий день двічі", err, len(sent))
	}
	// The night when the hour does not exist: 03:00 becomes 04:00 in Kyiv, the report still comes once.
	utc = time.Date(2027, 3, 28, 1, 0, 0, 0, time.UTC)
	loop.Live = func() (config.Digest, bool) {
		loc, _ := time.LoadLocation("Europe/Kyiv")
		return config.Digest{Hour: 3, Loc: loc}, true
	}
	for range 2 {
		if err := loop.Tick(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if len(sent) != 2 {
		t.Fatal("ніч переведення годинника", len(sent))
	}
}
