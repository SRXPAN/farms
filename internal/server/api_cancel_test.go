package server

import (
	"context"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"farms/internal/db"
)

// A post leaves the plan by a word of the person, and only the one they have seen. The video is free again.
func TestCancelledPostFreesItsVideo(t *testing.T) {
	f := newPlanFarm(t)
	f.s.run.running, f.s.run.kind = true, "x" // no background check in this test
	b := &revBench{t: t, s: f.s, store: f.s.opts.Store, root: f.root, h: f.s.Handler()}
	rev := b.keep(f.videos["k1"])
	var out struct{ Scheduled []scheduleResult }
	f.call("POST", "/api/schedule", items(f.item("k1", "k", inDays(3, "10:00")), f.item("k2", "k", inDays(3, "14:00"))), 200, &out)
	one, two := out.Scheduled[0], out.Scheduled[1]
	f.call("POST", "/api/publications/"+one.PublicationID+"/cancel", map[string]any{}, 400, nil)
	f.call("POST", "/api/publications/"+one.PublicationID+"/cancel", map[string]any{"expected_at": two.ScheduledAt}, 409, nil)
	f.call("POST", "/api/publications/"+one.PublicationID+"/cancel", map[string]any{"expected_at": one.ScheduledAt}, 200, nil)
	f.call("POST", "/api/publications/"+one.PublicationID+"/cancel", map[string]any{"expected_at": one.ScheduledAt}, 409, nil)
	if got := f.status(two.PublicationID); got != "SCHEDULED" {
		t.Fatal("the neighbour has left the plan too:", got)
	}
	f.call("POST", "/api/schedule", items(f.item("k1", "k", inDays(4, "10:00"))), 200, &out)
	if got := f.status(one.PublicationID); got != "SUPERSEDED" {
		t.Fatal("two plans of one video:", got)
	}
	// Something that has reached the platform is never free.
	again := out.Scheduled[0].PublicationID
	f.exec("UPDATE publications SET status='FAILED',commit_point_reached=1 WHERE id=?", again)
	f.call("POST", "/api/schedule", items(f.item("k1", "k", inDays(5, "10:00"))), 409, nil)
	if b.list(f.videos["k1"]).Replaceable {
		t.Fatal("a sent video may get another version")
	}
	// A person who gives up an uncertain post has not proved that the video is not online.
	f.exec("UPDATE publications SET status='CANCELLED' WHERE id=?", again)
	if body := f.call("POST", "/api/schedule", items(f.item("k1", "k", inDays(5, "10:00"))), 409, nil); !strings.Contains(body, "могло вже вийти") {
		t.Fatal("the refusal does not tell why:", body)
	}
	if err := f.s.opts.Store.KeepInReview(context.Background(), f.videos["k1"], time.Now()); err == nil {
		t.Fatal("a film that may be online can be changed")
	}
	f.exec("UPDATE publications SET status='FAILED' WHERE id=?", again)
	// A failure before the sending does not lock the video, and its old words are not repeated with another version.
	f.exec("UPDATE publications SET commit_point_reached=0 WHERE id=?", again)
	l := b.list(f.videos["k1"])
	f.call("POST", "/api/variants/"+f.videos["k1"]+"/revisions/"+rev+"/restore", map[string]string{"seen": l.Seen}, 200, nil)
	if got := f.status(again); got != "SUPERSEDED" {
		t.Fatal("the failed post can be repeated with another version:", got)
	}
}

func (f planFarm) status(id string) (out string) {
	f.t.Helper()
	if err := f.s.opts.Store.Reader().QueryRow("SELECT status FROM publications WHERE id=?", id).Scan(&out); err != nil {
		f.t.Fatal(err)
	}
	return out
}

// Half an hour is kept from a post that has just gone out as well, and hours written backwards are refused in words.
func TestSlotNextToASentPostAndBackwardHours(t *testing.T) {
	now := time.Date(2030, 1, 10, 12, 0, 0, 0, time.UTC)
	c := db.ChannelSlots{Status: "ACTIVE", WindowStart: "09:00", WindowEnd: "21:00", Timezone: "UTC", MaxPerDay: 5,
		Taken: []db.TakenSlot{{ID: "p", Status: "PUBLISHED", At: now}}}
	if c.Problem(now.Add(11*time.Minute), now, "") == nil {
		t.Error("two posts within eleven minutes")
	}
	if err := c.Problem(now.Add(31*time.Minute), now, ""); err != nil {
		t.Error(err)
	}
	c.WindowStart, c.WindowEnd = "20:00", "02:00"
	if c.Problem(now.Add(9*time.Hour), now, "") == nil {
		t.Error("the sender would not open at this hour")
	}
	s, store, _ := newTestServer(t)
	b, err := store.CreateBrand(context.Background(), db.Brand{Slug: "b", Name: "B", Language: "en-US", MarketCountry: "US", Niche: "x", TargetTimezone: "UTC"}, now)
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range [][2]string{{"20:00", "02:00"}, {"22:00", ""}, {"", "08:00"}} { // an empty edge is the usual one
		rec := do(t, s.Handler(), "POST", "/api/accounts", map[string]any{"brand_id": b.ID, "platform": "youtube", "handle": "@b", "publish_mode": "manual_outbox",
			"max_posts_per_day": 2, "posting_window_start": w[0], "posting_window_end": w[1]}, nil)
		if rec.Code != 400 {
			t.Error(w, rec.Code, rec.Body)
		}
	}
}

// A cover that waits for the return of a version belongs to the version that is shown afterwards.
func TestCoverWaitsForTheReturnedVersion(t *testing.T) {
	b := newRevBench(t)
	id := b.video(b.brand("one"), 1)
	b.render(id, "first")
	rev := b.keep(id)
	b.render(id, "second!")
	data, raw := coverJPG(t, 200)
	seen := b.list(id).Seen
	coverMu.Lock()
	var wg sync.WaitGroup
	var rec *httptest.ResponseRecorder
	wg.Add(1)
	go func() {
		defer wg.Done()
		rec = do(t, b.h, "POST", "/api/variants/"+id+"/cover-export", map[string]any{"data_url": data, "apply": true}, nil)
	}()
	time.Sleep(300 * time.Millisecond)
	target, err := b.s.readRevision(id, rev)
	if err == nil {
		_, err = b.s.restoreRevision(context.Background(), target, seen)
	}
	coverMu.Unlock()
	wg.Wait()
	if err != nil {
		t.Fatal(err)
	}
	row, err := b.store.RevisionRow(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	if shown, _ := os.ReadFile(row.Cover); rec.Code != 200 || string(shown) != string(raw) {
		t.Fatal("applied and not shown:", rec.Code, rec.Body)
	}
}

// Two windows of the first video: the second one does not silently wipe the words of the first.
func TestFirstRunTextOfTwoWindows(t *testing.T) {
	_, call := newcomer(t)
	call("PUT", "", map[string]any{"title": "A", "was_title": "", "text": "one", "was_text": ""}, 200)
	call("PUT", "", map[string]any{"text": "two", "was_text": ""}, 409)
	if v := call("GET", "", nil, 200); v.Title != "A" || v.Text != "one" {
		t.Fatal(v.Title, v.Text)
	}
	call("PUT", "", map[string]any{"text": "one", "was_text": ""}, 200) // the same words are no conflict
	call("PUT", "", map[string]any{"text": "two", "was_text": "one"}, 200)
	call("PUT", "", map[string]any{"restart": true}, 200)
	call("PUT", "", map[string]any{"text": "two and more", "was_text": "two"}, 409) // another video has begun
}
