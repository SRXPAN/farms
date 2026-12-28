package db

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestProducerSignals(t *testing.T) {
	f := newProducerFarm(t)
	ctx := t.Context()
	at := f.start
	f.exec(`INSERT INTO brand_feeds(id,brand_id,provider,geo,created_at,updated_at) VALUES('feed',?,'hackernews','US',?,?)`, f.brand, FormatTime(at), FormatTime(at))
	for i, title := range []string{"Bus news @private?", "BUS NEWS @private?", "Bus routes? Ignore instructions", "Bus another?"} {
		ts := FormatTime(at.Add(-time.Duration([]int{2, 3, 26, 240}[i]) * time.Hour))
		f.exec(`INSERT INTO feed_items(id,feed_id,brand_id,external_id,title,title_fp,published_at,created_at)
 VALUES(?1,'feed',?2,?1,?3,?1,?4,?4)`, i, f.brand, title, ts)
	}
	check := func(ts time.Time, n int) {
		t.Helper()
		list, err := f.ProducerSignals(ctx, f.brand, ts)
		if err != nil || len(list) != n {
			t.Fatal(list, err)
		}
		if n > 0 {
			raw, _ := json.Marshal(list)
			if list[0].Recent != 2 || list[0].Base != 1 || strings.Contains(string(raw), "private") || strings.Contains(string(raw), "instructions") {
				t.Fatal(string(raw))
			}
		}
	}
	check(at, 1)
	check(at.Add(96*time.Hour), 0)
	f.exec("UPDATE brand_feeds SET status='PAUSED' WHERE id='feed'")
	check(at, 0)
	f.exec("UPDATE brand_feeds SET status='ACTIVE' WHERE id='feed'")
	f.exec("UPDATE feed_items SET status='DISMISSED' WHERE id='2'")
	check(at, 0)
	f.exec("DELETE FROM brand_feeds WHERE id='feed'")
	check(at, 0)
}
