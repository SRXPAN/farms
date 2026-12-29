package pipeline

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"farms/internal/db"
)

// queueFarm has two brands, each with a channel and two approved videos that nobody has planned.
func queueFarm(t *testing.T, now time.Time) *Engine {
	t.Helper()
	root := t.TempDir()
	store := openRegressStore(t, root)
	for i, brand := range []string{"brand_a", "brand_b"} {
		seedBrand(t, store, brand, "uk-UA")
		for n := range 2 {
			file := writeVideo(t, filepath.Join(root, "temp", fmt.Sprintf("q%d_%d", i, n), "video.mp4"))
			seedReadyVariant(t, store, fmt.Sprintf("https://www.youtube.com/watch?v=queue%05d%d", i, n), brand, file, regressNow.Add(time.Duration(n)*time.Minute))
		}
	}
	if _, err := store.Writer().Exec("UPDATE sources SET status='CLIPPED'; UPDATE source_clips SET status='READY'"); err != nil { // cut already
		t.Fatal(err)
	}
	return &Engine{Root: root, Store: store, Now: func() time.Time { return now }}
}

func planned(t *testing.T, e *Engine) map[string][]time.Time {
	t.Helper()
	rows, err := e.Store.Reader().Query("SELECT account_id,scheduled_at FROM publications ORDER BY account_id,scheduled_at")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	out := map[string][]time.Time{}
	for rows.Next() {
		var acc, raw string
		if err := rows.Scan(&acc, &raw); err != nil {
			t.Fatal(err)
		}
		at, err := db.ParseTime(raw)
		if err != nil {
			t.Fatal(err)
		}
		out[acc] = append(out[acc], at)
	}
	return out
}

// A press on «Обробити чергу» never adds a post to the plan. It makes the folders of the plan of its own brand only.
func TestAPressOnTheQueuePlansNothing(t *testing.T) {
	ctx, e := context.Background(), queueFarm(t, regressNow)
	e.noPlan = true
	var sum RunSummary
	if err := e.scheduleAndExportReady(ctx, &sum); err != nil || len(planned(t, e)) != 0 {
		t.Fatal("the press planned posts", planned(t, e), err)
	}
	e.noPlan = false
	vars, err := e.Store.ListVariantsByStatus(ctx, "READY", e.now())
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range vars {
		e.scheduleVariant(ctx, v, map[string][]db.Variant{}, &sum)
	}
	for brand, want := range map[string]int{"brand_a": 2, "brand_b": 2, "": 4} {
		if view, err := PreviewQueue(ctx, e.Store, brand, e.now()); err != nil || view != (QueueView{Folders: want}) {
			t.Fatalf("%q: %+v %v", brand, view, err)
		}
	}
	e.noPlan, e.brand = true, "brand_a"
	if err := e.scheduleAndExportReady(ctx, &sum); err != nil || sum.PublicationsExported != 2 {
		t.Fatal(sum, err)
	}
	waiting, err := e.Store.ListOutboxPublications(ctx, "SCHEDULED")
	if err != nil || len(waiting) != 2 || waiting[0].BrandID != "brand_b" || waiting[1].BrandID != "brand_b" {
		t.Fatal("a folder of another brand was made", waiting, err)
	}
}

// Late in the evening every candidate falls on the same minute. The posts of one channel still keep half an hour apart.
func TestTheAutopilotKeepsPostsApart(t *testing.T) {
	for _, hour := range []int{10, 18} { // 12:00 and 20:00 in Kyiv, the window closes at 21:00
		now := time.Date(2026, 12, 9, hour, 40, 0, 0, time.UTC)
		e := queueFarm(t, now)
		if err := e.scheduleAndExportReady(context.Background(), &RunSummary{}); err != nil {
			t.Fatal(err)
		}
		for acc, at := range planned(t, e) {
			if len(at) != 2 || at[1].Sub(at[0]) < 30*time.Minute || at[0].Before(now) {
				t.Errorf("%d h, %s: %v", hour, acc, at)
			}
		}
	}
}

func TestADonorVideoOfAnotherBrandIsNotTouched(t *testing.T) {
	e := Engine{brand: "brand_a", subscriptions: db.Subscriptions{"own": {"brand_a": true}, "foreign": {"brand_b": true}, "nobody": {}}}
	for id, want := range map[string]bool{"own": true, "foreign": false, "nobody": false, "by hand": true} {
		if e.sourceInScope(id) != want {
			t.Error(id)
		}
	}
}
