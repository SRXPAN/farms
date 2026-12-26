package server

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"farms/internal/db"
)

// One batch marks or deletes several shots. A stale list changes nothing, a clone keeps its files.
func TestShotsBulk(t *testing.T) {
	ctx, now := context.Background(), time.Now()
	s, store, root := newTestServer(t)
	h := s.Handler()
	one, err := store.CreateTopic(ctx, createBrand(t, h, "source", "en-US", "US"), "City", nil, now)
	if err != nil {
		t.Fatal(err)
	}
	two, err := store.CreateTopic(ctx, createBrand(t, h, "target", "de-DE", "DE"), "Stadt", nil, now)
	if err != nil {
		t.Fatal(err)
	}
	if err = store.SetAutoTopic(ctx, two.ID, false, 1, 1, true); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, "data", "assets", "topics", one.ID, "shots")
	if err = os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	var rows []db.TopicShot
	for i, name := range []string{"a", "b", "c"} {
		sh := db.TopicShot{SourceURL: "https://example.org/city", SourceTitle: "City walk", DurationMs: 3000,
			FilePath: filepath.Join(dir, name+".mp4"), ThumbPath: filepath.Join(dir, name+".jpg")}
		if i == 0 {
			sh.TextHint = &db.ShotTextHint{Label: "text", Frames: 3, Hits: 2}
		} else if i == 1 {
			sh.TextHint = &db.ShotTextHint{Label: "clear", Frames: 3}
		}
		for _, p := range []string{sh.FilePath, sh.ThumbPath} {
			if err = os.WriteFile(p, []byte(name), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		rows = append(rows, sh)
	}
	rows, err = store.InsertTopicShots(ctx, one.ID, rows, now)
	if err != nil || len(rows) != 3 {
		t.Fatal(rows, err)
	}
	ids := []string{rows[0].ID, rows[1].ID, rows[2].ID}
	bulk := func(action string, list []string, code int) (reply struct {
		Done    int      `json:"done"`
		Skipped []string `json:"skipped"`
	}) {
		t.Helper()
		rec := do(t, h, "POST", "/api/topics/"+one.ID+"/shots/bulk", map[string]any{"action": action, "shot_ids": list}, nil)
		if rec.Code != code {
			t.Fatalf("%s: %d %s", action, rec.Code, rec.Body)
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &reply)
		return reply
	}
	counts := func(clean, rejected, untagged int) {
		t.Helper()
		tp, err := store.GetTopic(ctx, one.ID)
		if err != nil || tp.ShotsClean != clean || tp.ShotsRejected != rejected || tp.ShotsUntagged != untagged {
			t.Fatalf("counters: %+v %v", tp, err)
		}
	}
	if tp, _ := store.GetTopic(ctx, one.ID); tp.ShotsScanned != 2 || tp.ShotsText != 1 {
		t.Fatalf("text counters: %+v", tp)
	}
	bulk("wipe", ids, 400)
	bulk("accept", nil, 400)
	bulk("accept", []string{"../x"}, 400)
	bulk("accept", append([]string{"shot_missing"}, ids...), 409) // nothing changes
	counts(0, 0, 3)
	if r := bulk("accept", append(ids, ids[0]), 200); r.Done != 3 {
		t.Fatal(r)
	}
	counts(3, 0, 0)
	bulk("reject", ids[:2], 200)
	counts(1, 2, 0)
	bulk("accept", ids[:2], 200)

	clone := rows[0]
	clone.SharedFrom = rows[0].ID
	if _, err = store.InsertTopicShots(ctx, two.ID, []db.TopicShot{clone}, now); err != nil {
		t.Fatal(err)
	}
	lock, err := db.AcquireDaemonLock(db.StageLockPath(s.opts.LockPath, db.StageProduce))
	if err != nil {
		t.Fatal(err)
	}
	bulk("delete", ids[:2], 409)
	_ = lock.Release()
	bulk("delete", []string{ids[0], "shot_missing"}, 409)
	counts(3, 0, 0)
	if r := bulk("delete", ids[:2], 200); r.Done != 2 || len(r.Skipped) != 0 {
		t.Fatal(r)
	}
	counts(1, 0, 0)
	if _, err = os.Stat(rows[0].FilePath); err != nil {
		t.Fatal("the clone lost its file", err)
	}
	if _, err = os.Stat(rows[1].FilePath); !os.IsNotExist(err) {
		t.Fatal("an orphan file stays", err)
	}

	var node struct {
		Input struct {
			Topics []studioTopic `json:"topics"`
		} `json:"input"`
		Output struct {
			Shots []studioShot `json:"shots"`
		} `json:"output"`
	}
	rec := do(t, h, "GET", "/api/studio/node?type=scout&brand="+one.BrandID+"&topic="+one.ID, nil, nil)
	if err = json.Unmarshal(rec.Body.Bytes(), &node); err != nil || len(node.Output.Shots) != 1 || len(node.Input.Topics) != 1 {
		t.Fatal(rec.Body, err)
	}
	if sh := node.Output.Shots[0]; sh.SourceName != "City walk" || sh.SourceID != rows[2].SourceID() || sh.CreatedAt == "" {
		t.Fatalf("donor of the shot: %+v", sh)
	}
	if tp := node.Input.Topics[0]; tp.Clean != 1 || tp.MinClean != 8 {
		t.Fatalf("topic row: %+v", tp)
	}
}

func TestShotSourceTellsUploadsApart(t *testing.T) {
	a, b := db.TopicShot{SourceURL: "local://upload", SourceTitle: "one"}, db.TopicShot{SourceURL: "local://upload", SourceTitle: "two"}
	if a.SourceID() == b.SourceID() {
		t.Fatal("two files share one source")
	}
	short, long := db.TopicShot{SourceURL: "https://youtu.be/dQw4w9WgXcQ"}, db.TopicShot{SourceURL: "https://www.youtube.com/watch?v=dQw4w9WgXcQ"}
	if short.SourceID() != long.SourceID() {
		t.Fatal("one donor video has two sources")
	}
}
