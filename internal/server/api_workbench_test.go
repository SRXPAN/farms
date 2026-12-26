package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"farms/internal/db"
)

type requestCheck func(method, path string, body any, status int) string

func workbench(t *testing.T) (*Server, requestCheck, db.Topic, db.PlatformAccount) {
	t.Helper()
	t.Setenv("JITTER_MIN_MINUTES", "-15")
	t.Setenv("JITTER_MAX_MINUTES", "25")
	t.Setenv("HTTP_ADDR", "127.0.0.1:8080")
	t.Setenv("AUTOPILOT_ENABLED", "false")
	t.Setenv("DISK_MIN_FREE_GB", "1")
	s, store, root := newTestServer(t)
	if err := os.CopyFS(filepath.Join(root, "config"), os.DirFS("../../config")); err != nil {
		t.Fatal(err)
	}
	h := s.Handler()
	request := func(method, path string, body any, status int) string {
		t.Helper()
		if method != "GET" {
			for _, modify := range []func(*http.Request){
				func(r *http.Request) { r.Header.Del("X-Factory-UI") },
				func(r *http.Request) { r.Header.Set("Origin", "http://example.org") },
				func(r *http.Request) { r.Host = "example.org" },
			} {
				if rec := do(t, h, method, path, body, modify); rec.Code != 403 {
					t.Fatalf("unguarded %s %s", method, path)
				}
			}
		}
		rec := do(t, h, method, path, body, nil)
		if rec.Code != status {
			t.Fatalf("%s %s: got %d want %d: %s", method, path, rec.Code, status, rec.Body)
		}
		return rec.Body.String()
	}
	now := time.Now()
	ctx := context.Background()
	b, err := store.CreateBrand(ctx, db.Brand{Slug: "studio", Name: "Studio", Language: "en-US", MarketCountry: "US", Niche: "space", TargetTimezone: "UTC"}, now)
	if err != nil {
		t.Fatal(err)
	}
	a, err := store.CreateAccount(ctx, db.PlatformAccount{BrandID: b.ID, Platform: "youtube", Handle: "@channel"}, now)
	if err != nil {
		t.Fatal(err)
	}
	topic, err := store.CreateTopic(ctx, b.ID, "Space", nil, now)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.run.wait)
	return s, request, topic, a
}

func TestWorkbenchControl(t *testing.T) {
	s, request, topic, _ := workbench(t)
	if s.loop == nil {
		t.Fatal("missing loop")
	}
	command := func(action string, code int) {
		request("POST", "/api/autopilot", map[string]string{"action": action}, code)
	}
	command("on", 409)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); s.loop.Run(ctx) }()
	defer func() { cancel(); <-done }()
	wait := func(ready func() bool) {
		deadline := time.Now().Add(5 * time.Second)
		for !ready() {
			if time.Now().After(deadline) {
				t.Fatal("timer not ready")
			}
			time.Sleep(time.Millisecond)
		}
	}
	wait(func() bool { return s.loop.Status().Online })
	command("tick", 409)
	command("on", 200)
	wait(func() bool { return s.loop.Status().Next != "" })
	command("tick", 200)
	wait(func() bool { return s.loop.Status().Next != "" })
	command("off", 200)
	if !strings.Contains(request("GET", "/api/autopilot", nil, 200), `"enabled":false`) {
		t.Fatal("not paused")
	}
	path := "/api/topics/" + topic.ID + "/autopilot"
	request("PUT", path, map[string]int{"posts_per_day": 2}, 400)
	request("PUT", path, map[string]any{"autopilot_enabled": true, "posts_per_day": 2, "min_clean_shots": 11}, 200)
	if !strings.Contains(request("GET", "/api/topics", nil, 200), `"min_clean_shots":11`) {
		t.Fatal("settings")
	}
	channel := map[string]any{"brand_id": topic.BrandID, "url": "https://youtube.com/@sample", "poll_interval_min": 15}
	request("POST", "/api/channels", channel, 201)
	request("POST", "/api/channels", channel, 201)
	var list []db.Channel
	if err := json.Unmarshal([]byte(request("GET", "/api/channels", nil, 200)), &list); err != nil || len(list) != 1 || !list[0].BrandActive {
		t.Fatal(list, err)
	}
	path = "/api/channels/" + list[0].ID
	request("PUT", path, map[string]string{"status": "DELETE"}, 400)
	request("PUT", path, map[string]string{"status": "PAUSED"}, 200)
	for _, p := range []string{"/api/channels/poll", "/api/metrics/collect"} {
		request("POST", p, json.RawMessage("null"), 400)
		request("POST", p, map[string]bool{"unrecognized": true}, 400)
		request("POST", p, struct{}{}, 202)
		s.run.wait()
		if snap := s.run.snapshot(); snap.Error != "" {
			t.Fatal(snap)
		}
	}
	request("PUT", path, map[string]string{"status": "ACTIVE"}, 200)
	request("DELETE", path, nil, 200)
	if strings.TrimSpace(request("GET", "/api/channels", nil, 200)) != "[]" {
		t.Fatal("channel not deleted")
	}
}

func TestWorkbenchStatsAndSchedule(t *testing.T) {
	t.Setenv("META_ACCESS_TOKEN", "example_sensitive")
	s, request, topic, a := workbench(t)
	ctx := context.Background()
	store := s.opts.Store
	now := time.Now().UTC()
	start := now.Truncate(24 * time.Hour)
	end := start.AddDate(0, 0, 7)
	var first string
	for i, state := range []string{"PUBLISHED", "ACTION_REQUIRED", "SCHEDULED", "EXPORTED", "SCHEDULED"} {
		v, err := store.CreateTopicVideo(ctx, topic, "", "{}", now)
		if err != nil {
			t.Fatal(err)
		}
		when := start.Add(time.Duration(i) * time.Hour)
		if i == 4 {
			when = end
		}
		p, _, err := store.CreateOrGetPublication(ctx, db.Publication{VariantID: v.ID, AccountID: a.ID, Platform: a.Platform, ScheduledAt: db.FormatTime(when)}, now)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = store.Writer().Exec("UPDATE publications SET status=?,published_at=?,studio_visibility=? WHERE id=?", state, db.FormatTime(now.AddDate(0, 0, -19)), "public", p.ID); err != nil {
			t.Fatal(err)
		}
		if i != 0 {
			continue
		}
		first = p.ID
		if err = store.AddTopicAngle(ctx, db.TopicAngle{TopicID: topic.ID, VariantID: v.ID, AngleTitle: "Orbit example_sensitive"}, now); err != nil {
			t.Fatal(err)
		}
		for j, val := range []int64{10, 25, 35} {
			if err = store.SaveMetric(ctx, p.ID, db.Metric{Views: &val}, nil, now.AddDate(0, 0, []int{-18, -2, 0}[j])); err != nil {
				t.Fatal(err)
			}
		}
	}
	if _, err := store.Writer().Exec("UPDATE platform_accounts SET health_status='COOLDOWN',zero_view_streak=3,last_error_screenshot='hidden.png'"); err != nil {
		t.Fatal(err)
	}
	path := "/api/publications/" + first + "/clicks"
	request("POST", path, map[string]int{"clicks": -1}, 400)
	request("POST", path, map[string]int{"clicks": 12}, 200)
	body := request("GET", "/api/analytics", nil, 200)
	var data db.Insights
	if err := json.Unmarshal([]byte(body), &data); err != nil || strings.Contains(body, "example_sensitive") || len(data.Videos) != 1 || data.Videos[0].Clicks != 12 ||
		*data.Videos[0].Views != 35 || len(data.Days) != 14 || data.Days[0].Views != 10 || data.Days[12].Views != 25 || data.Days[13].Views != 35 ||
		len(data.Angles[topic.BrandID]) != 0 || data.Accounts[0].Streak != 3 {
		t.Fatal(body, err)
	}
	request("POST", "/api/accounts/"+a.ID+"/reset-shield", struct{}{}, 200)
	if !strings.Contains(request("GET", "/api/analytics", nil, 200), "HEALTHY") {
		t.Fatal("reset")
	}
	request("GET", "/api/calendar", nil, 400)
	body = request("GET", "/api/calendar?start="+db.FormatTime(start)+"&end="+db.FormatTime(end), nil, 200)
	var slots []db.Slot
	if err := json.Unmarshal([]byte(body), &slots); err != nil || len(slots) != 4 || slots[0].Visibility != "public" ||
		slots[1].Previous != slots[0].Scheduled || slots[1].Status != "ACTION_REQUIRED" || !slots[1].Screenshot || strings.Contains(body, "hidden.png") {
		t.Fatal(body, err)
	}
	body = request("GET", "/api/calendar?start="+db.FormatTime(end)+"&end="+db.FormatTime(end.AddDate(0, 0, 7)), nil, 200)
	if err := json.Unmarshal([]byte(body), &slots); err != nil || len(slots) != 1 || slots[0].Previous != db.FormatTime(start.Add(3*time.Hour)) {
		t.Fatal("previous week", body, err)
	}
}

func TestWorkbenchDraft(t *testing.T) {
	local := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": `{"reply":"Hello example_sensitive"}`}}}})
	}))
	defer local.Close()
	t.Setenv("LLM_BASE_URL", local.URL+"/v1")
	t.Setenv("LLM_PROVIDER", "lmstudio")
	t.Setenv("LLM_API_KEY", "example_sensitive")
	_, request, _, _ := workbench(t)
	request("POST", "/api/reply", map[string]string{"comment": " "}, 400)
	out := request("POST", "/api/reply", map[string]string{"comment": "hello"}, 200)
	if !strings.Contains(out, "Hello") || strings.Contains(out, "example_sensitive") {
		t.Fatal(out)
	}
}

func TestWorkbenchStoryboard(t *testing.T) {
	t.Setenv("TTS_PROVIDER", "edge")
	var scenes []map[string]any
	for i := range 6 {
		scenes = append(scenes, map[string]any{"shot": i + 1, "narration": "the new city is alive and you can feel it in every street of the map"})
	}
	raw, _ := json.Marshal(map[string]any{"angle_title": "New city", "scenes": scenes, "hook_text": "The city", "caption_text": "A city"})
	local := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": string(raw)}}}})
	}))
	defer local.Close()
	t.Setenv("LLM_BASE_URL", local.URL+"/v1")
	t.Setenv("LLM_PROVIDER", "lmstudio")
	t.Setenv("LLM_ROUTING_MODE", "single")
	s, request, topic, a := workbench(t)
	ctx := context.Background()
	store := s.opts.Store
	now := time.Now()
	var shots []db.TopicShot
	for i := 0; i < 7; i++ {
		shots = append(shots, db.TopicShot{FilePath: fmt.Sprint(i), DurationMs: 3000})
	}
	shots[0].FilePath = filepath.Join(s.opts.Root, "data", "first.mp4")
	shots[0].ThumbPath = filepath.Join(s.opts.Root, "data", "first.jpg")
	for _, name := range []string{shots[0].FilePath, shots[0].ThumbPath} {
		if err := os.WriteFile(name, []byte("first frame"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	shots[1].ThumbPath = filepath.Join(s.opts.Root, "data", "retired.jpg")
	shots, err := store.InsertTopicShots(ctx, topic.ID, shots, now)
	if err != nil {
		t.Fatal(err)
	}
	for _, sh := range shots[:6] {
		if err = store.MarkTopicShot(ctx, sh.ID, true); err != nil {
			t.Fatal(err)
		}
	}
	request("POST", "/api/topics/top_missing/make", nil, 404)
	request("POST", "/api/topics/"+topic.ID+"/make", map[string]any{"other": true}, 400)
	generate := "/api/topics/" + topic.ID + "/generate"
	request("POST", generate, map[string]any{"draft": true, "count": 2}, 400)
	request("POST", "/api/topics/"+topic.ID+"/make", map[string]any{"draft": true}, 202)
	s.run.wait()
	drafts, err := store.StoryDrafts(ctx)
	if err != nil || len(drafts[topic.ID]) != 1 || s.run.snapshot().Error != "" {
		t.Fatal(err, drafts, s.run.snapshot())
	}
	id := drafts[topic.ID][0]
	if due, err := store.ListVariantsByStatus(ctx, "MUTATED", now); err != nil || len(due) != 0 || !strings.Contains(request("GET", "/api/topics", nil, 200), id) {
		t.Fatalf("draft visibility: %v %v", due, err)
	}
	path := "/api/variants/" + id + "/storyboard"
	var editor storyPreview
	if err = json.Unmarshal([]byte(request("GET", path, nil, 200)), &editor); err != nil || len(editor.Choices) != 6 {
		t.Fatal(err)
	}
	if len(editor.Media) != len(editor.Choices) || editor.Media[shots[0].ID] != (choiceMedia{Video: true, Thumb: true}) {
		t.Fatalf("expected playable clean shot in preview: %+v", editor.Media)
	}
	if _, ok := editor.Media[shots[6].ID]; ok || editor.Media[shots[1].ID] != (choiceMedia{}) {
		t.Fatal("rejected or missing files must not be offered as playable previews")
	}
	const inline = "/api/studio/script/scene"
	same := map[string]any{"variant_id": id, "scene_idx": 0, "revision": editor.Edit.Revision,
		"narration": " " + editor.Edit.Scenes[0].Narration + " ", "shot_id": editor.Edit.Scenes[0].ShotID}
	if !strings.Contains(request("PUT", inline, same, 200), `"changed":false`) {
		t.Fatal("an unchanged scene should not invalidate the current render")
	}
	change := map[string]any{"variant_id": id, "scene_idx": 0, "revision": editor.Edit.Revision,
		"narration": "The city wakes up and you can feel it in every street of the map", "shot_id": shots[6].ID}
	request("PUT", inline, change, 400)
	change["shot_id"] = editor.Edit.Scenes[1].ShotID
	request("PUT", inline, change, 400)
	change["shot_id"] = ""
	request("PUT", inline, change, 200)
	request("PUT", inline, change, 409)
	if err = json.Unmarshal([]byte(request("GET", path, nil, 200)), &editor); err != nil || editor.Edit.Scenes[0].Narration != change["narration"] {
		t.Fatal("draft narration missing", err)
	}
	edit := editor.Edit
	original := edit.Scenes[0].ShotID
	for _, bad := range []string{edit.Scenes[1].ShotID, shots[6].ID, "shot_other"} {
		edit.Scenes[0].ShotID = bad
		request("PUT", path, edit, 400)
	}
	edit.Scenes[0].ShotID = original
	// The maker keeps the text between its steps: checked, saved, still waiting for its author.
	draft := func(e any) map[string]any {
		out := map[string]any{"draft": true}
		raw, _ := json.Marshal(e)
		_ = json.Unmarshal(raw, &out)
		return out
	}
	short := draft(edit)
	short["scenes"].([]any)[0].(map[string]any)["narration"] = " "
	request("PUT", path, short, 400)
	edit.Hook = "A kept hook"
	request("PUT", path, draft(edit), 200)
	request("PUT", path, draft(edit), 400) // the old revision
	if kept, err := store.GetVariantView(ctx, id); err != nil || !kept.StoryboardHold || !strings.Contains(kept.ScriptJSON, edit.Hook) {
		t.Fatal("the kept text is lost", err)
	}
	if err = json.Unmarshal([]byte(request("GET", path, nil, 200)), &editor); err != nil || editor.Words[0] <= 0 || editor.Words[1] <= editor.Words[0] {
		t.Fatal("the accepted length is missing", editor.Words, err)
	}
	edit = editor.Edit
	edit.Hook = "A new hook"
	request("PUT", path, edit, 202)
	s.run.wait()
	saved, err := store.GetVariantView(ctx, id)
	if err != nil || saved.StoryboardHold || !strings.Contains(saved.ScriptJSON, edit.Hook) {
		t.Fatal(s.run.snapshot(), err)
	}
	if !strings.Contains(request("GET", "/api/topics/"+topic.ID+"/angles", nil, 200), edit.Hook) {
		t.Fatal("edited hook missing in topic memory")
	}
	request("PUT", path, edit, 400)
	_, _, err = store.CreateOrGetPublication(ctx, db.Publication{VariantID: id, AccountID: a.ID, Platform: a.Platform, ScheduledAt: db.FormatTime(now)}, now)
	if err != nil {
		t.Fatal(err)
	}
	request("GET", path, nil, 409)
	change["revision"] = edit.Revision
	request("PUT", inline, change, 409)
}
