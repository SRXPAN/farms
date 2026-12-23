package db

import (
	"context"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"farms/migrations"
)

func settlementEvents(now time.Time) (TrackerEvent, TrackerEvent) {
	at := FormatTime(now.Add(-time.Hour))
	slug, click, tx := strings.Repeat("a", 32), strings.Repeat("b", 32), strings.Repeat("c", 64)
	return TrackerEvent{Seq: 1, Slug: slug, Click: click, Tx: click, Kind: "click", Status: "approved", At: at},
		TrackerEvent{Seq: 2, Slug: slug, Click: click, Tx: tx, Cents: 437, Kind: "conversion", Status: "pending", At: at}
}

func TestSettlementMirrorsExactlyOnceAcrossReports(t *testing.T) {
	ctx := context.Background()
	s, _ := geoSetup(t)
	now := time.Date(2025, 12, 15, 12, 0, 0, 0, time.UTC)
	click, sale := settlementEvents(now)
	execSeed(t, s, `UPDATE publications SET published_at=?,status='PUBLISHED',tracker_origin='shop',
 studio_visibility='public',redirect_slug=? WHERE id='pub_uk'`, FormatTime(now.Add(-2*time.Hour)), sale.Slug)
	before := int64(0)
	accept := func(confirmed, waiting int64, events ...TrackerEvent) {
		t.Helper()
		if err := s.MirrorPage(ctx, "shop", before, events, false, now); err != nil {
			t.Fatal(err)
		}
		before = events[len(events)-1].Seq
		pl, err := s.Economics(ctx, "", now)
		if err != nil || len(pl.Accounts) != 1 {
			t.Fatal(pl, err)
		}
		a := pl.Accounts[0]
		if a.CPA != confirmed || a.Pending != waiting || a.Clicks != 1 || a.Conversions-a.Refunds != int(confirmed/437) {
			t.Fatalf("incorrect ledger for %v: %+v", events, a)
		}
		p, err := s.PlanAllocation(ctx, now, "auto", AllocationPreview, func(*AllocationPlan) {})
		if err != nil || len(p.Channels) != 1 || p.Channels[0].Signals.TrackerMicro != confirmed*10000 || p.Channels[0].Signals.TrackerIncomplete {
			t.Fatal(p, err)
		}
	}
	reject := func(bad TrackerEvent) {
		t.Helper()
		if err := s.MirrorPage(ctx, "shop", before, []TrackerEvent{bad}, false, now); err == nil {
			t.Fatal("accepted", bad)
		}
		if got, err := s.TrackerCursor(ctx, "shop"); err != nil || got != before {
			t.Fatal("cursor advanced", got, err)
		}
	}
	accept(0, 437, click, sale)
	sale.Seq = 5 // gaps caused by D1 conflict resolution are normal
	for _, status := range []string{"", "overpaid", "refund"} {
		bad := sale
		bad.Status = status
		reject(bad)
	}
	sale.Status = "approved"
	changed := sale
	changed.Cents++
	reject(changed)
	accept(437, 0, sale)
	sale.Seq = 9
	sale.Status = "pending"
	reject(sale)
	sale.Status = "paid"
	accept(437, 0, sale)
	refund := sale
	refund.Seq, refund.Kind, refund.Status = 11, "refund", "refund"
	accept(0, 0, refund)
	sale.Seq = 12
	reject(sale)
	var n int
	if err := s.Reader().QueryRow("SELECT count(*) FROM tracker_events").Scan(&n); err != nil || n != 3 {
		t.Fatal(n, err)
	}
}

func TestSettlementUpgradeReplaysOldMirrorWithoutAssumingApproval(t *testing.T) {
	ctx := context.Background()
	s, err := Open(filepath.Join(t.TempDir(), "factory.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	old := fstest.MapFS{}
	files, err := fs.Glob(migrations.FS, "*.sql")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range files {
		if name >= "0022" {
			continue
		}
		raw, err := migrations.FS.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		old[name] = &fstest.MapFile{Data: raw}
	}
	if err = s.MigrateFS(ctx, old); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	click, sale := settlementEvents(now)
	for _, e := range []TrackerEvent{click, sale} {
		execSeed(t, s, `INSERT INTO tracker_events VALUES('shop',?,?,?,?,?,?,?)`, e.Seq, e.Slug, e.Kind, e.Click, e.Tx, e.Cents, e.At)
	}
	execSeed(t, s, "INSERT INTO tracker_cursor VALUES('shop',2,?,0)", sale.At)
	if err = s.MigrateFS(ctx, migrations.FS); err != nil {
		t.Fatal(err)
	}
	check := func(seq int64, stale int, money int64) {
		t.Helper()
		var got, amount int64
		var incomplete int
		if err := s.Reader().QueryRow(`SELECT seq,incomplete,(SELECT sum(recognized_cents) FROM tracker_ledger)
    FROM tracker_cursor WHERE origin='shop'`).Scan(&got, &incomplete, &amount); err != nil || got != seq || incomplete != stale || amount != money {
			t.Fatal(got, incomplete, amount, err)
		}
	}
	check(0, 1, 0)
	if err = s.MirrorPage(ctx, "shop", 0, []TrackerEvent{click}, false, now); err != nil {
		t.Fatal(err)
	}
	check(1, 1, 0)
	if err = s.MirrorPage(ctx, "shop", 1, []TrackerEvent{sale}, false, now); err != nil {
		t.Fatal(err)
	}
	check(2, 0, 0)
	sale.Seq, sale.Status = 4, "paid"
	if err = s.MirrorPage(ctx, "shop", 2, []TrackerEvent{sale}, false, now); err != nil {
		t.Fatal(err)
	}
	check(4, 0, 437)
}
