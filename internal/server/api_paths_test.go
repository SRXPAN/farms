package server

import (
	"net/http"
	"path/filepath"
	"strings"
	"testing"
)

// Where the farm lies names the Windows account of the owner. Lists, checks and studios tell only the place inside it.
// /api/health and /api/info keep the root: the shell checks by it that the running core serves the same farm.
func TestAnswersDoNotNameTheFolderOfTheFarm(t *testing.T) {
	f := newPlanFarm(t)
	f.exec("UPDATE variants SET video_path=? WHERE id=?", filepath.Join(f.root, "temp", "v", "video.mp4"), f.videos["k1"])
	slash := filepath.ToSlash(f.root)
	escaped := strings.ReplaceAll(f.root, `\`, `\\`)
	video := "/api/variants/" + f.videos["k1"]
	for _, path := range []string{
		"/api/free-audio", "/api/devices", "/api/economics", "/api/feeds", "/api/first-run", "/api/integrations", "/api/activity", "/api/missions",
		"/api/proxies", "/api/zero-touch", "/api/producer-weekly", "/api/readiness", "/api/setup", "/api/support", "/api/telegram", "/api/research", "/api/topics",
		"/api/updates", "/api/exports", "/api/autopilot", "/api/channels", "/api/analytics", "/api/calendar", "/api/maintenance", "/api/doctor", "/api/brands",
		"/api/accounts", "/api/sources", "/api/clips", "/api/variants", "/api/run", "/api/publications",
		"/api/variants?preview_id=" + f.videos["k1"], video + "/notes", video + "/storyboard", video + "/passport",
	} {
		rec := do(t, f.s.Handler(), "GET", path, nil, nil)
		if rec.Code != http.StatusOK {
			continue
		}
		body := rec.Body.String()
		for _, form := range []string{slash, escaped} {
			if at := strings.Index(body, form); at >= 0 {
				t.Errorf("%s names the folder: …%s", path, body[max(0, at-60):min(len(body), at+len(form)+60)])
			}
		}
	}
	if body := do(t, f.s.Handler(), "GET", "/api/variants", nil, nil).Body.String(); !strings.Contains(body, `"video_path":"temp`) {
		t.Fatalf("the place inside the farm stays: %.400s", body)
	}
	if body := do(t, f.s.Handler(), "GET", "/api/info", nil, nil).Body.String(); strings.Contains(body, "env_path") {
		t.Fatal("nobody needs the place of the settings file")
	}
}
