package server

import (
	"context"
	"encoding/json"
	"farms/migrations"
	"io/fs"
	"strings"
	"testing"
	"time"

	"farms/internal/db"
)

func TestReconcileDelivery(t *testing.T) {
	s, call, topic, a := workbench(t)
	store := s.opts.Store
	ctx := context.Background()
	now := time.Now()
	files, err := fs.Glob(migrations.FS, "*.sql")
	if err != nil || len(files) == 0 {
		t.Fatalf("embedded migrations: %v", err)
	}
	for _, key := range []string{"version", "git_commit", "vcs_modified", files[len(files)-1]} {
		if !strings.Contains(call("GET", "/api/info", nil, 200), key) {
			t.Fatal(key)
		}
	}
	// NEEDS_HUMAN is what a crash past the commit point leaves behind. It needs the same three exits.
	for _, stuck := range []string{"retry", "cancel", "confirm", "retry NEEDS_HUMAN", "cancel NEEDS_HUMAN", "confirm NEEDS_HUMAN"} {
		action, state, _ := strings.Cut(stuck, " ")
		if state == "" {
			state = "ACTION_REQUIRED"
		}
		v, err := store.CreateTopicVideo(ctx, topic, "", "{}", now)
		if err != nil {
			t.Fatal(err)
		}
		p, _, err := store.CreateOrGetPublication(ctx, db.Publication{VariantID: v.ID, AccountID: a.ID, Platform: a.Platform, ScheduledAt: db.FormatTime(now)}, now)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = store.Writer().Exec(`UPDATE publications SET status=?,studio_visibility='private',commit_point_reached=1,retry_count=2,error_code='CAPTCHA' WHERE id=?`, state, p.ID); err != nil {
			t.Fatal(err)
		}
		if _, err = store.ManualRetry(ctx, "publication", p.ID, state == "ACTION_REQUIRED", now); err == nil {
			t.Fatal("bypassed operator check")
		}
		path := "/api/publications/" + p.ID + "/resolve"
		body := map[string]any{"action": action}
		call("POST", path, body, 400)
		body["verified"] = true
		if action == "confirm" {
			body["visibility"] = "public"
			for _, link := range []string{"https://youtube.com/shorts/x", "https://example.net/v", "http://youtube.com/shorts/x", "https://user:pass@youtube.com/shorts/secret", "https://tiktok.com/@demo/video/1"} {
				body["url"] = link
				call("POST", path, body, 400)
			}
			suffix := "8"
			if state == "NEEDS_HUMAN" {
				suffix = "9" // one post cannot close two slots
			}
			body["url"] = "https://www.youtube.com/shorts/abc1234567" + suffix + "?si=discard"
		}
		call("POST", path, body, 200)
		call("POST", path, body, 400)
		var status, vis, link string
		var committed, retries int
		if err = store.Reader().QueryRow(`SELECT status,studio_visibility,commit_point_reached,retry_count,coalesce(post_url,'') FROM publications WHERE id=?`, p.ID).Scan(&status, &vis, &committed, &retries, &link); err != nil {
			t.Fatal(err)
		}
		switch action {
		case "confirm":
			if status != "PUBLISHED" || vis != "public" || !strings.HasPrefix(link, "https://youtube.com/shorts/abc1234567") || strings.Contains(link, "?") {
				t.Fatal(status, vis, link)
			}
		case "retry":
			if status != "SCHEDULED" || vis != "private" || committed != 0 || retries != 0 {
				t.Fatal(status, vis, committed, retries)
			}
		case "cancel":
			again, existed, err := store.CreateOrGetPublication(ctx, p, now)
			if err != nil || !existed || again.ID != p.ID || status != "CANCELLED" {
				t.Fatal(again, err)
			}
		}
	}
}

func TestVisibilityAndForcedReview(t *testing.T) {
	s, call, topic, a := workbench(t)
	store := s.opts.Store
	ctx := context.Background()
	now := time.Now().UTC()
	for _, vis := range []string{"public", "private", "unlisted", "draft", ""} {
		v, err := store.CreateTopicVideo(ctx, topic, "", "{}", now)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = store.Writer().Exec("UPDATE variants SET status='REVIEW_BUFFER',qc_status='FAILED',video_path='temp/review.mp4' WHERE id=?", v.ID); err != nil {
			t.Fatal(err)
		}
		path := "/api/variants/" + v.ID + "/approve"
		call("POST", path, nil, 400)
		call("POST", path, map[string]bool{"force": false}, 400)
		call("POST", path, map[string]bool{"force": true}, 200)
		p, _, err := store.CreateOrGetPublication(ctx, db.Publication{VariantID: v.ID, AccountID: a.ID, Platform: a.Platform, ScheduledAt: db.FormatTime(now)}, now)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = store.Writer().Exec(`UPDATE publications SET status=CASE WHEN ?1='draft' THEN 'DRAFT_UPLOADED' ELSE 'PUBLISHED' END,studio_visibility=nullif(?1,''),published_at=?2 WHERE id=?3`, vis, db.FormatTime(now), p.ID); err != nil {
			t.Fatal(err)
		}
		if _, err = store.Writer().Exec("INSERT INTO publication_metrics(publication_id,views,clicks,collected_at) VALUES(?,10,2,?)", p.ID, db.FormatTime(now)); err != nil {
			t.Fatal(err)
		}
	}
	var data db.Insights
	if err := json.Unmarshal([]byte(call("GET", "/api/analytics", nil, 200)), &data); err != nil || len(data.Videos) != 1 || data.Drafts != 1 || data.Private != 1 || data.Unlisted != 1 || data.Unknown != 1 || data.Days[13].Views != 10 {
		t.Fatal(data, err)
	}
	report, err := store.GetStatusReport(ctx, "")
	for _, k := range []string{"PUBLISHED", "PRIVATE", "UNLISTED", "DRAFT_UPLOADED", "UNKNOWN"} {
		if err != nil || report.Counts["publications"][k] != 1 {
			t.Fatal(report, err)
		}
	}
	d, err := store.Digest(ctx, now.Add(-time.Hour), now)
	if err != nil || d.Published != 1 || d.Private != 1 || d.Unlisted != 1 || d.Unknown != 1 || d.Drafts != 1 || d.Views != 10 || d.Clicks != 2 {
		t.Fatal(d, err)
	}
}
