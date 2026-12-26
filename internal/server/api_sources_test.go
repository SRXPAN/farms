package server

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"farms/internal/db"
	"farms/internal/models"
)

// The same failed video must look failed in the list, the counters and the studio.
func TestSourcesTellOneStoryEverywhere(t *testing.T) {
	s, request, topic, _ := workbench(t)
	ctx, store, brand := context.Background(), s.opts.Store, topic.BrandID
	now := time.Now().UTC()
	var added struct{ Source db.Source }
	if err := json.Unmarshal([]byte(request("POST", "/api/sources", map[string]string{"url": "https://www.youtube.com/watch?v=dQw4w9WgXcQ"}, 200)), &added); err != nil {
		t.Fatal(err)
	}
	id := added.Source.ID
	if ok, err := store.ClaimJob(ctx, db.TableSources, id, "PENDING", "DOWNLOADING", "boot", now); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if _, err := store.RecordFailure(ctx, db.TableSources, id, "DOWNLOADING", models.CoreErrTransient, "timeout", now.Add(-24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	want := db.SourceSummary{Total: 1, Failed: 1, RetryOverdue: 1}
	var sum db.SourceSummary
	if json.Unmarshal([]byte(request("GET", "/api/sources/summary", nil, 200)), &sum) != nil || sum != want {
		t.Fatalf("summary %+v", sum)
	}
	var list []db.Source
	if json.Unmarshal([]byte(request("GET", "/api/sources", nil, 200)), &list) != nil || len(list) != 1 || list[0].State != db.SourceFailed || !list[0].RetryOverdue {
		t.Fatalf("list %+v", list)
	}
	type studio struct {
		Settings struct {
			Every int  `json:"poll_every_min"`
			Limit int  `json:"max_donor_min"`
			Auto  bool `json:"auto_process_new"`
		} `json:"settings"`
		Output struct {
			Sources []db.Source      `json:"sources"`
			Summary db.SourceSummary `json:"summary"`
		} `json:"output"`
	}
	read := func(raw string) (out studio) {
		t.Helper()
		if err := json.Unmarshal([]byte(raw), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	node := read(request("GET", "/api/studio/node?type=sources&brand="+brand, nil, 200))
	if node.Output.Summary != want || len(node.Output.Sources) != 1 || node.Output.Sources[0].State != db.SourceFailed {
		t.Fatalf("studio %+v", node.Output)
	}
	// Before the first save the studio shows what is in force: the default interval and the .env limit.
	if node.Settings.Every != 180 || node.Settings.Limit != 45 || !node.Settings.Auto {
		t.Fatalf("defaults %+v", node.Settings)
	}
	save := func(settings map[string]any, status int) string {
		return request("PUT", "/api/studio/node/settings", map[string]any{"type": "sources", "brand_id": brand, "settings": settings}, status)
	}
	save(map[string]any{"poll_every_min": 5}, 400)
	save(map[string]any{"max_donor_min": 44}, 400)
	save(map[string]any{"poll_every_min": 360, "max_donor_min": 30, "auto_process_new": false}, 200)
	node = read(request("GET", "/api/studio/node?type=sources&brand="+brand, nil, 200))
	if node.Settings.Every != 360 || node.Settings.Limit != 30 || node.Settings.Auto {
		t.Fatalf("not saved %+v", node.Settings)
	}

	// An own RSS address is accepted, a local one is not.
	request("POST", "/api/feeds", map[string]string{"brand_id": brand, "provider": "custom_rss", "target": "http://127.0.0.1/rss"}, 400)
	var feed db.BrandFeed
	if json.Unmarshal([]byte(request("POST", "/api/feeds", map[string]string{"brand_id": brand, "provider": "custom_rss", "target": "site.example/rss"}, 201)), &feed) != nil || feed.Target != "https://site.example/rss" {
		t.Fatalf("feed %+v", feed)
	}
	request("DELETE", "/api/feeds/"+feed.ID, nil, 200)

	// Retry returns the video to the queue, a second one has nothing to do.
	var reply struct{ Retried int }
	if json.Unmarshal([]byte(request("POST", "/api/sources/retry-failed", map[string]any{"ids": []string{id}}, 200)), &reply) != nil || reply.Retried != 1 {
		t.Fatal(reply)
	}
	if json.Unmarshal([]byte(request("GET", "/api/sources/summary", nil, 200)), &sum) != nil || sum != (db.SourceSummary{Total: 1, Queued: 1}) {
		t.Fatalf("after retry %+v", sum)
	}
	request("DELETE", "/api/sources/"+id, nil, 200)
	request("DELETE", "/api/sources/"+id, nil, 404)

	// With nothing to check the refresh is a short local job.
	request("POST", "/api/sources/refresh", map[string]bool{"x": true}, 400)
	request("POST", "/api/sources/refresh", struct{}{}, 202)
	s.run.wait()
	if snap := s.run.snapshot(); snap.Error != "" {
		t.Fatal(snap)
	}
}
