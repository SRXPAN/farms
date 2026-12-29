package server

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"farms/internal/db"
	"farms/internal/outbox"
)

// planFarm holds two brands with two approved videos each: a neighbour of the same brand and one of another.
type planFarm struct {
	t       *testing.T
	s       *Server
	root    string
	videos  map[string]string // k1, k2 of Kyiv, n1, n2 of New York
	account map[string]string // k, n
}

func newPlanFarm(t *testing.T) planFarm {
	t.Helper()
	for key, value := range map[string]string{"JITTER_MIN_MINUTES": "0", "JITTER_MAX_MINUTES": "0", "DISK_MIN_FREE_GB": "1", "AUTOPILOT_ENABLED": "false"} {
		t.Setenv(key, value)
	}
	s, store, root := newTestServer(t)
	f, ctx, now := planFarm{t, s, root, map[string]string{}, map[string]string{}}, context.Background(), time.Now()
	for _, x := range [][2]string{{"k", "Europe/Kyiv"}, {"n", "America/New_York"}} {
		b, err := store.CreateBrand(ctx, db.Brand{Slug: x[0], Name: "Brand " + x[0], Language: "en-US", MarketCountry: "US", Niche: "space", TargetTimezone: x[1]}, now)
		if err != nil {
			t.Fatal(err)
		}
		a, err := store.CreateAccount(ctx, db.PlatformAccount{BrandID: b.ID, Platform: "youtube", Handle: "@" + x[0], MaxPostsPerDay: 2, PostingWindowStart: "09:00", PostingWindowEnd: "21:00"}, now)
		if err != nil {
			t.Fatal(err)
		}
		f.account[x[0]] = a.ID
		topic, err := store.CreateTopic(ctx, b.ID, "topic "+x[0], nil, now)
		if err != nil {
			t.Fatal(err)
		}
		for i := 1; i <= 2; i++ {
			v, err := store.CreateTopicVideo(ctx, topic, "", `{"caption_text":"Caption"}`, now)
			if err != nil {
				t.Fatal(err)
			}
			dir := filepath.Join(root, "temp", v.ID)
			_ = os.MkdirAll(dir, 0o755)
			_ = os.WriteFile(filepath.Join(dir, "video.mp4"), []byte("mp4 "+v.ID), 0o600)
			f.exec("UPDATE variants SET status='READY',storyboard_hold=0,qc_status='PASSED',video_path=? WHERE id=?", filepath.Join(dir, "video.mp4"), v.ID)
			f.videos[fmt.Sprint(x[0], i)] = v.ID
		}
	}
	f.exec("UPDATE platform_accounts SET account_status='ACTIVE',warmup_started_at=NULL")
	return f
}

func (f planFarm) exec(query string, args ...any) {
	f.t.Helper()
	if _, err := f.s.opts.Store.Writer().Exec(query, args...); err != nil {
		f.t.Fatal(err)
	}
}

func (f planFarm) call(method, path string, body any, status int, out any) string {
	f.t.Helper()
	rec := do(f.t, f.s.Handler(), method, path, body, nil)
	if rec.Code != status {
		f.t.Fatalf("%s %s: got %d want %d: %s", method, path, rec.Code, status, rec.Body)
	}
	if out != nil {
		if err := json.Unmarshal(rec.Body.Bytes(), out); err != nil {
			f.t.Fatal(err)
		}
	}
	return rec.Body.String()
}

// posts counts the live posts of one video, or of the whole farm.
func (f planFarm) posts(video string) (n int) {
	f.t.Helper()
	if err := f.s.opts.Store.Reader().QueryRow("SELECT count(*) FROM publications WHERE (?1='' OR variant_id=?1) AND status!='SUPERSEDED'", video).Scan(&n); err != nil {
		f.t.Fatal(err)
	}
	return n
}

func (f planFarm) item(video, account, local string) scheduleItem {
	f.t.Helper()
	v, err := f.s.opts.Store.GetVariantView(context.Background(), f.videos[video])
	if err != nil {
		f.t.Fatal(err)
	}
	return scheduleItem{VariantID: v.ID, Revision: v.UpdatedAt, AccountID: f.account[account], Local: local}
}

func items(list ...scheduleItem) map[string]any { return map[string]any{"items": list} }

func inDays(n int, hm string) string {
	return time.Now().UTC().AddDate(0, 0, n).Format(time.DateOnly) + "T" + hm
}

func TestOneVideoIsPlannedAloneInTheTimeOfItsChannel(t *testing.T) {
	f := newPlanFarm(t)
	var opts struct{ Videos []scheduleVideo }
	f.call("POST", "/api/schedule/options", map[string]any{"variant_ids": []string{f.videos["k1"]}}, 200, &opts)
	if len(opts.Videos) != 1 || opts.Videos[0].Timezone != "Europe/Kyiv" || len(opts.Videos[0].Channels) != 1 || opts.Videos[0].Channels[0].Local == "" || opts.Videos[0].Channels[0].Blocked != "" {
		t.Fatalf("options: %+v", opts)
	}
	if f.posts("") != 0 {
		t.Fatal("looking at the options must not plan anything")
	}
	at := inDays(3, "10:15")
	var out struct{ Scheduled, Failed []scheduleResult }
	f.call("POST", "/api/schedule", items(f.item("k1", "k", at)), 200, &out)
	if len(out.Scheduled) != 1 || f.posts(f.videos["k1"]) != 1 || f.posts("") != 1 {
		t.Fatalf("only the named video gets a post: %+v, all posts %d", out, f.posts(""))
	}
	moment, err := db.ParseTime(out.Scheduled[0].ScheduledAt)
	if err != nil || moment.In(channelZone("Europe/Kyiv")).Format(wallLayout) != at {
		t.Fatalf("%s is not %s in Kyiv", out.Scheduled[0].ScheduledAt, at)
	}
	// A second press repeats the same choice; another time for the same video is a conflict.
	f.call("POST", "/api/schedule", items(f.item("k1", "k", at)), 200, &out)
	if !out.Scheduled[0].Repeated || f.posts("") != 1 {
		t.Fatalf("a double press made a second post: %+v", out)
	}
	f.call("POST", "/api/schedule", items(f.item("k1", "k", inDays(4, "10:15"))), 409, nil)
	// The package for a manual upload is ready at once.
	if found, _ := filepath.Glob(filepath.Join(f.root, "outbox", "*", f.account["k"], "*", "video.mp4")); len(found) != 1 {
		t.Fatalf("packages: %v", found)
	}
}

func TestPlanningRefusesWhatWasNotChosen(t *testing.T) {
	f := newPlanFarm(t)
	f.call("POST", "/api/schedule", items(), 400, nil)
	f.call("POST", "/api/schedule/options", map[string]any{"variant_ids": []string{}}, 400, nil)
	f.call("POST", "/api/outbox/export", map[string]any{}, 405, nil) // the old request took every ready video of the farm
	day := inDays(3, "10:00")
	stale := f.item("k1", "k", day)
	stale.Revision = "2020-01-01T00:00:00Z"
	for name, it := range map[string]scheduleItem{
		"stale revision": stale, "channel of another brand": f.item("k1", "n", day), "past": f.item("k1", "k", inDays(-2, "10:00")),
		"closed hour": f.item("k1", "k", inDays(3, "03:00")), "end of the window": f.item("k1", "k", inDays(3, "21:00")),
	} {
		if body := f.call("POST", "/api/schedule", items(it), 409, nil); strings.Contains(body, "SQL") {
			t.Errorf("%s: %s", name, body)
		}
	}
	noTime := f.item("k1", "k", "")
	f.call("POST", "/api/schedule", items(noTime), 400, nil)
	f.exec("UPDATE variants SET status='REVIEW_BUFFER' WHERE id=?", f.videos["k2"])
	f.call("POST", "/api/schedule", items(f.item("k2", "k", day)), 409, nil)
	if f.posts("") != 0 {
		t.Fatal("a refusal left a post behind")
	}
}

func TestChosenListPlansExactlyTheseVideos(t *testing.T) {
	f := newPlanFarm(t)
	var opts struct{ Videos []scheduleVideo }
	f.call("POST", "/api/schedule/options", map[string]any{"variant_ids": []string{f.videos["k1"], f.videos["k2"], f.videos["n1"]}}, 200, &opts)
	var list []scheduleItem
	for _, v := range opts.Videos {
		list = append(list, scheduleItem{VariantID: v.VariantID, Revision: v.Revision, AccountID: v.Channels[0].AccountID, Local: v.Channels[0].Local})
	}
	if list[0].Local == list[1].Local {
		t.Fatal("two videos of one channel are offered the same time")
	}
	var out struct{ Scheduled, Failed []scheduleResult }
	f.call("POST", "/api/schedule", items(list...), 200, &out)
	if len(out.Scheduled) != 3 || f.posts(f.videos["n2"]) != 0 || f.posts("") != 3 {
		t.Fatalf("%+v, posts %d", out, f.posts(""))
	}
	// One refusal in a list is named and does not stop the rest.
	f = newPlanFarm(t)
	day := inDays(5, "11:00")
	f.call("POST", "/api/schedule", items(f.item("k1", "k", day), f.item("k2", "k", inDays(5, "11:10")), f.item("n1", "n", day)), 200, &out)
	if len(out.Scheduled) != 2 || len(out.Failed) != 1 || out.Failed[0].VariantID != f.videos["k2"] || !strings.Contains(out.Failed[0].Error, "30 хвилин") {
		t.Fatalf("%+v", out)
	}
}

func TestMoveChecksTheChannelAndKeepsNeighbours(t *testing.T) {
	f := newPlanFarm(t)
	var out struct{ Scheduled, Failed []scheduleResult }
	f.call("POST", "/api/schedule", items(f.item("k1", "k", inDays(3, "10:00")), f.item("k2", "k", inDays(3, "15:00")), f.item("n1", "n", inDays(3, "10:00"))), 200, &out)
	if len(out.Scheduled) != 3 {
		t.Fatalf("%+v", out)
	}
	at := func(id string) (v string) {
		_ = f.s.opts.Store.Reader().QueryRow("SELECT scheduled_at FROM publications WHERE id=?", id).Scan(&v)
		return v
	}
	id, was := out.Scheduled[0].PublicationID, out.Scheduled[0].ScheduledAt
	path := "/api/publications/" + id + "/reschedule"
	move := func(local, expected string, status int) string {
		t.Helper()
		return f.call("POST", path, map[string]string{"local": local, "expected_at": expected, "account_id": f.account["k"]}, status, nil)
	}
	for name, local := range map[string]string{"night": inDays(4, "02:00"), "neighbour": inDays(3, "15:20"), "past": inDays(-1, "10:00")} {
		if move(local, was, 409); at(id) != was {
			t.Fatalf("%s moved the post", name)
		}
	}
	move(inDays(4, "12:00"), "2020-01-01T00:00:00Z", 409)
	f.exec("UPDATE platform_accounts SET max_posts_per_day=1 WHERE id=?", f.account["k"])
	move(inDays(3, "11:30"), was, 200) // the same day already counts this post
	was = at(id)
	f.exec("UPDATE publications SET scheduled_at=? WHERE id=?", db.FormatTime(time.Now().AddDate(0, 0, 6)), out.Scheduled[1].PublicationID)
	f.call("POST", path, map[string]string{"local": time.Now().AddDate(0, 0, 6).In(channelZone("Europe/Kyiv")).Format(time.DateOnly) + "T09:01", "expected_at": was}, 409, nil)
	move(inDays(4, "12:00"), was, 200)
	if got, _ := db.ParseTime(at(id)); got.In(channelZone("Europe/Kyiv")).Format(wallLayout) != inDays(4, "12:00") {
		t.Fatal("the time of the channel was not kept", got)
	}
	if at(out.Scheduled[2].PublicationID) != out.Scheduled[2].ScheduledAt {
		t.Fatal("a post of another brand moved")
	}
	// The ready folder follows its post to the new date.
	dir, _, _, _ := outbox.PackageDir(f.root, db.PublicationDetail{Publication: db.Publication{ID: id, AccountID: f.account["k"], ScheduledAt: at(id)}, TargetTimezone: "Europe/Kyiv"})
	raw, err := os.ReadFile(filepath.Join(dir, "meta.json"))
	if err != nil || !strings.Contains(string(raw), at(id)) || !strings.Contains(string(raw), "12:00") {
		t.Fatalf("package: %s %v", raw, err)
	}
	if all, _ := filepath.Glob(filepath.Join(f.root, "outbox", "*", "*", id)); len(all) != 1 {
		t.Fatalf("two folders of one post: %v", all)
	}
}

func TestChannelTimeKnowsTheClockChange(t *testing.T) {
	for wall, want := range map[string]string{"2026-03-28T10:00": "08:00", "2026-03-29T10:00": "07:00", "2026-10-25T03:30": "00:30", "2026-10-26T10:00": "08:00"} {
		if got, err := channelTime(wall, "Europe/Kyiv"); err != nil || got.Format("15:04") != want {
			t.Errorf("%s: %v %v, want %s UTC", wall, got, err, want)
		}
	}
	if _, err := channelTime("2026-03-29T03:30", "Europe/Kyiv"); err == nil {
		t.Error("an hour that does not exist was accepted")
	}
}

func TestCalendarWeekUsesTheDateOfTheChannel(t *testing.T) {
	f := newPlanFarm(t)
	f.exec("UPDATE platform_accounts SET posting_window_start='00:00',posting_window_end='23:59'")
	var out struct{ Scheduled, Failed []scheduleResult }
	// 22:30 in New York is the next day in Kyiv and in UTC.
	f.call("POST", "/api/schedule", items(f.item("n1", "n", "2030-03-09T22:30"), f.item("k1", "k", "2030-03-10T00:30")), 200, &out)
	var week []calendarSlot
	f.call("GET", "/api/calendar?from=2030-03-03", nil, 200, &week)
	if len(week) != 1 || week[0].Local != "2030-03-09T22:30" || week[0].Timezone != "America/New_York" {
		t.Fatalf("%+v", week)
	}
	f.call("GET", "/api/calendar?from=2030-03-10", nil, 200, &week)
	if len(week) != 1 || week[0].Local != "2030-03-10T00:30" {
		t.Fatalf("%+v", week)
	}
	f.call("GET", "/api/calendar?from=yesterday", nil, 400, nil)
}
