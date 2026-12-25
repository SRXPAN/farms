package server

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"farms/internal/db"
	"farms/internal/pipeline"
)

func TestDeleteShotKeepsCloneFilesAndActiveRenders(t *testing.T) {
	for _, cloneFirst := range []bool{false, true} {
		name := "original_first"
		if cloneFirst {
			name = "clone_first"
		}
		t.Run(name, func(t *testing.T) {
			ctx, now := context.Background(), time.Now()
			s, store, root := newTestServer(t)
			h := s.Handler()
			brand := createBrand(t, h, "source", "en-US", "US")
			target := createBrand(t, h, "target", "de-DE", "DE")
			one, err := store.CreateTopic(ctx, brand, "City", nil, now)
			if err != nil {
				t.Fatal(err)
			}
			two, err := store.CreateTopic(ctx, target, "Stadt", nil, now)
			if err != nil {
				t.Fatal(err)
			}
			if err = store.SetAutoTopic(ctx, two.ID, false, 1, 1, true); err != nil {
				t.Fatal(err)
			}
			dir := filepath.Join(root, "data", "assets", "topics", one.ID, "shots")
			if err = os.MkdirAll(filepath.Join(dir, "thumbs"), 0755); err != nil {
				t.Fatal(err)
			}
			files := []string{filepath.Join(dir, "city.mp4")}
			for _, suffix := range []string{".jpg", ".first.jpg", ".last.jpg"} {
				files = append(files, filepath.Join(dir, "thumbs", "city"+suffix))
			}
			for _, p := range files {
				if err = os.WriteFile(p, []byte("original"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			sh := db.TopicShot{SourceURL: "https://example.org/city", FilePath: files[0], ThumbPath: files[1], DurationMs: 3000}
			add := func(topic string, row db.TopicShot) string {
				t.Helper()
				rows, err := store.InsertTopicShots(ctx, topic, []db.TopicShot{row}, now)
				if err != nil || len(rows) != 1 {
					t.Fatal(rows, err)
				}
				if err = store.MarkTopicShot(ctx, rows[0].ID, true); err != nil {
					t.Fatal(err)
				}
				return rows[0].ID
			}
			source := add(one.ID, sh)
			sh.SharedFrom = source
			clone := add(two.ID, sh)
			check := func(id string, expected int) {
				t.Helper()
				r := do(t, h, "DELETE", "/api/shots/"+id, nil, nil)
				if r.Code != expected {
					t.Fatalf("delete: %d %s", r.Code, r.Body)
				}
			}
			checkFiles := func(id string) {
				t.Helper()
				for _, p := range files {
					b, err := os.ReadFile(p)
					if err != nil || string(b) != "original" {
						t.Fatal(p, err)
					}
				}
				r := do(t, h, "GET", "/media/shot/"+id+"/video", nil, nil)
				if r.Code != 200 || r.Body.String() != "original" {
					t.Fatal(r.Code)
				}
			}
			lock, err := db.AcquireDaemonLock(db.StageLockPath(s.opts.LockPath, db.StageProduce))
			if err != nil {
				t.Fatal(err)
			}
			check(source, 409)
			if err = lock.Release(); err != nil {
				t.Fatal(err)
			}
			first, last := source, clone
			if cloneFirst {
				first, last = clone, source
			}
			check(first, 200)
			check(first, 404)
			if err = pipeline.PruneShotFiles(ctx, store, root, []db.TopicShot{sh}); err != nil {
				t.Fatal(err)
			}
			checkFiles(last)
			check(last, 200)
			for _, p := range files {
				if _, err := os.Stat(p); !os.IsNotExist(err) {
					t.Fatalf("orphaned %s: %v", p, err)
				}
			}
			if _, err := store.InsertTopicShots(ctx, two.ID, []db.TopicShot{sh}, now); err == nil {
				t.Fatal("stale clone resurrected removed file")
			}
		})
	}
}

func TestDeleteShotProtectsDraftAndUnrelatedData(t *testing.T) {
	ctx, now := context.Background(), time.Now()
	s, store, root := newTestServer(t)
	h := s.Handler()
	brand := createBrand(t, h, "draft", "en-US", "US")
	topic, err := store.CreateTopic(ctx, brand, "Draft", nil, now)
	if err != nil {
		t.Fatal(err)
	}
	sentinel := filepath.Join(root, "data", "protected.mp4")
	if err = os.WriteFile(sentinel, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	rows, err := store.InsertTopicShots(ctx, topic.ID, []db.TopicShot{{FilePath: sentinel, ThumbPath: sentinel, DurationMs: 3000}}, now)
	if err != nil || len(rows) != 1 {
		t.Fatal(err)
	}
	id := rows[0].ID
	if err = pipeline.PruneShotFiles(ctx, store, root, []db.TopicShot{{FilePath: sentinel}}); err != nil {
		t.Fatal(err)
	}
	if _, err = store.CreateTopicVideo(ctx, topic, "voice", `{"shot_ids":["`+id+`"]}`, now); err != nil {
		t.Fatal(err)
	}
	if rec := do(t, h, "DELETE", "/api/shots/"+id, nil, nil); rec.Code != 409 {
		t.Fatalf("draft not protected: %d %s", rec.Code, rec.Body)
	}
	if _, err = store.GetTopicShot(ctx, id); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(sentinel); err != nil || string(b) != "keep" {
		t.Fatal(err)
	}
}
