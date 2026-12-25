package scheduler

import (
	"context"
	"strings"
	"testing"
	"time"

	"farms/internal/config"
	"farms/internal/db"
	"farms/internal/pipeline"
)

// A slot that silently waits past its time on a working channel produces one alert with the reason;
// the same slots are not repeated every tick, a newly stuck slot alerts again at once.
func TestStuckSlotsAlertOnce(t *testing.T) {
	ctx := context.Background()
	_, store := openTestStore(t, false)
	now := time.Now().UTC()
	old := now.Add(-3 * time.Hour)
	b, err := store.CreateBrand(ctx, db.Brand{Slug: "st", Name: "St", Niche: "tech", Language: "en-US", MarketCountry: "US", TargetTimezone: "UTC"}, old)
	if err != nil {
		t.Fatal(err)
	}
	a, err := store.CreateAccount(ctx, db.PlatformAccount{BrandID: b.ID, Platform: "youtube", Handle: "@stuck", AccountStatus: "ACTIVE"}, old)
	if err != nil {
		t.Fatal(err)
	}
	if err = store.ConfigurePublisher(ctx, a.ID, db.PublisherSettings{Mode: "camoufox", ProxyKey: "PROXY_ST_1"}); err != nil {
		t.Fatal(err)
	}
	ts := db.FormatTime(old)
	for i, id := range []string{"p1", "p2"} {
		for _, q := range []struct {
			sql  string
			args []any
		}{
			{`INSERT INTO sources(id,url,origin_platform,external_id,status,created_at,updated_at) VALUES(?,?,'youtube',?,'CLIPPED',?,?)`,
				[]any{"s" + id, "https://y/" + id, "e" + id, ts, ts}},
			{`INSERT INTO source_clips(id,source_id,start_ms,end_ms,status,created_at,updated_at) VALUES(?,?,0,20000,'READY',?,?)`,
				[]any{"c" + id, "s" + id, ts, ts}},
			{`INSERT INTO variants(id,clip_id,brand_id,recipe_id,language,status,created_at,updated_at) VALUES(?,?,?,'r','en-US','READY',?,?)`,
				[]any{"v" + id, "c" + id, b.ID, ts, ts}},
		} {
			if _, err = store.Writer().Exec(q.sql, q.args...); err != nil {
				t.Fatal(err)
			}
		}
		at := db.FormatTime(old.Add(time.Duration(i) * 30 * time.Minute))
		if i == 1 {
			at = db.FormatTime(now.Add(-time.Hour))
		}
		if _, _, err = store.CreateOrGetPublication(ctx, db.Publication{ID: id, VariantID: "v" + id, AccountID: a.ID, Platform: "youtube", ScheduledAt: at}, old); err != nil {
			t.Fatal(err)
		}
	}
	var got []string
	loop := New(pipeline.PassOptions{Store: store}, config.Growth{}, func(msg string) { got = append(got, msg) })
	if err := loop.checkStuck(ctx, now); err != nil || len(got) != 1 {
		t.Fatal("one overdue slot must alert", got, err)
	}
	if !strings.Contains(got[0], "1 слотів") || !strings.Contains(got[0], "@stuck") || !strings.Contains(got[0], "вхід") {
		t.Fatal(got[0])
	}
	if err := loop.checkStuck(ctx, now.Add(10*time.Minute)); err != nil || len(got) != 1 {
		t.Fatal("the same slot is not repeated every tick", got)
	}
	if err := loop.checkStuck(ctx, now.Add(70*time.Minute)); err != nil || len(got) != 2 || !strings.Contains(got[1], "2 слотів") {
		t.Fatal("a newly stuck slot alerts at once", got)
	}
	if _, err := store.MarkChannelBanned(ctx, a.ID, "strike", now); err != nil {
		t.Fatal(err)
	}
	if err := loop.checkStuck(ctx, now.Add(8*time.Hour)); err != nil || len(got) != 2 {
		t.Fatal("a channel the owner banned is not reported as stuck", got)
	}
}
