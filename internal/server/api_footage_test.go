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
	"farms/internal/monetize"
	"farms/internal/pipeline"
)

// The inspector of a scene, the rights of a source and the report of a topic, over the real routes.
func TestSceneFootageOverHTTP(t *testing.T) {
	s, request, topic, _ := workbench(t)
	ctx, store, now := context.Background(), s.opts.Store, time.Now()
	dir := filepath.Join(s.opts.Root, "data", "lib")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	add := func(name, page, terms string, tags ...string) string {
		t.Helper()
		file := filepath.Join(dir, name+".mp4")
		if err := os.WriteFile(file, []byte(name), 0o600); err != nil {
			t.Fatal(err)
		}
		rows, err := store.InsertTopicShots(ctx, topic.ID, []db.TopicShot{{SourceURL: page, License: terms, SourceTitle: name, FilePath: file, DurationMs: 12000}}, now)
		if err != nil || len(rows) != 1 {
			t.Fatal(rows, err)
		}
		if err := store.ApplyShotVerdicts(ctx, []db.ShotVerdict{{ShotID: rows[0].ID, Tags: tags, IsClean: true}}); err != nil {
			t.Fatal(err)
		}
		return rows[0].ID
	}
	free := map[int]string{}
	for i := range 4 {
		free[i] = add(fmt.Sprintf("night %d", i), fmt.Sprintf("https://commons.wikimedia.org/wiki/File:Night_%d.webm", i), "CC0", "night", "street")
	}
	donor := add("tour", "https://youtu.be/tour1234567", "", "night", "street")
	again := add("tour two", "https://youtu.be/tour1234567", "", "city")

	v, err := store.CreateStoryboard(ctx, topic, db.Storyboard{Script: strings.ReplaceAll(bareScript, "%TOPIC%", topic.ID), Preset: monetize.Short40, Hold: true, AngleTitle: "Quiet escape",
		Text: &db.ScriptText{OrderKey: "k", Review: `{"critic":"m"}`}}, now.Add(-time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	open := func(scene int) (view pipeline.SceneView) {
		t.Helper()
		if err := json.Unmarshal([]byte(request("GET", fmt.Sprintf("/api/studio/script/footage?variant=%s&scene=%d", v.ID, scene), nil, 200)), &view); err != nil {
			t.Fatal(err)
		}
		return view
	}
	// The window never asks for a thumbnail that is gone.
	if raw := request("GET", "/api/studio/script/footage?scene=1&variant="+v.ID, nil, 200); strings.Count(raw, `"has_thumb":`) != 6 || strings.Contains(raw, `"has_thumb":true`) {
		t.Fatal(raw)
	}
	view := open(1)
	if view.Pick != nil || view.Revision == "" || view.Need.Kind == "" || len(view.Choices) != 6 {
		t.Fatalf("%+v", view)
	}
	for _, c := range view.Choices {
		if closed := c.ShotID == donor || c.ShotID == again; c.Usable == closed || c.Rights.Allowed == closed {
			t.Fatalf("%+v", c)
		}
	}
	for _, bad := range []string{"variant=" + v.ID, "variant=" + v.ID + "&scene=0", "variant=../x&scene=1", "variant=" + v.ID + "&scene=9"} {
		request("GET", "/api/studio/script/footage?"+bad, nil, 400)
	}
	put := func(revision, shot string, scene, status int) {
		t.Helper()
		request("PUT", "/api/studio/script/footage", map[string]any{"variant_id": v.ID, "revision": revision, "scene": scene, "shot_id": shot}, status)
	}
	put("stale", free[3], 1, 409)
	put(view.Revision, donor, 1, 400)
	put(view.Revision, free[3], 9, 400)
	lock, err := db.AcquireDaemonLock(db.StageLockPath(s.opts.LockPath, db.StageProduce))
	if err != nil {
		t.Fatal(err)
	}
	put(view.Revision, free[3], 1, 409)
	if err := lock.Release(); err != nil {
		t.Fatal(err)
	}
	put(view.Revision, free[3], 1, 200)
	put(view.Revision, free[2], 1, 409) // the second window still holds the old script
	view = open(1)
	if view.Pick == nil || view.Pick.Shot != free[3] || view.Pick.By != "author" {
		t.Fatalf("%+v", view.Pick)
	}

	// The rights: one decision for the whole source, with a proof, and a way back.
	path := "/api/shots/" + donor + "/rights"
	var r rightsView
	read := func(raw string) {
		t.Helper()
		if err := json.Unmarshal([]byte(raw), &r); err != nil {
			t.Fatal(err)
		}
	}
	read(request("GET", path, nil, 200))
	if r.Permit.Allowed || r.Shots != 2 || r.Grant != nil || len(r.Kinds) != 4 || len(r.Platforms) != 1 {
		t.Fatalf("%+v", r)
	}
	request("GET", "/api/shots/shot_none/rights", nil, 404)
	request("PUT", path, map[string]any{"kind": "contract"}, 400)
	request("PUT", path, map[string]any{"kind": "contract", "proof": "letter 7", "platforms": []string{"myspace"}}, 400)
	read(request("PUT", path, map[string]any{"kind": "contract", "proof": "letter 7"}, 200))
	if !r.Permit.Allowed || r.Grant.Proof != "letter 7" {
		t.Fatalf("%+v", r)
	}
	put(open(2).Revision, donor, 2, 200)
	var report pipeline.FootageReport
	footage := func() {
		t.Helper()
		report = pipeline.FootageReport{}
		if err := json.Unmarshal([]byte(request("GET", "/api/topics/"+topic.ID+"/footage", nil, 200)), &report); err != nil {
			t.Fatal(err)
		}
	}
	footage()
	if len(report.Blocked) != 0 || report.VariantID != v.ID || len(report.Scenes) != 3 || report.Scenes[1].State != "ok" || report.Clean != 72 {
		t.Fatalf("%+v", report)
	}
	request("PUT", path, map[string]any{"kind": "denied"}, 200)
	footage()
	if len(report.Blocked) != 0 && report.Blocked[0].Rights.Allowed || report.Clean != 48 {
		t.Fatalf("%+v", report)
	}
	read(request("PUT", path, map[string]any{"kind": ""}, 200))
	if r.Grant != nil || r.Permit.Allowed {
		t.Fatalf("%+v", r)
	}
	request("GET", "/api/topics/none/footage", nil, 404)
	request("POST", "/api/studio/script/footage/find", map[string]any{"variant_id": v.ID, "revision": "stale", "scene": 1}, 409)
	request("POST", "/api/studio/script/footage/find", map[string]any{"variant_id": v.ID, "scene": 1}, 400)
}
