package db

import (
	"context"
	"errors"
	"testing"
	"time"
)

func seedDelivery(t *testing.T, s *Store, brandID string) {
	t.Helper()
	ts := FormatTime(time.Now())
	execSeed(t, s, `INSERT INTO platform_accounts(id,brand_id,platform,handle,execution_mode,account_status,publish_mode,created_at,updated_at)
 VALUES('acc_d',?,'youtube','@d','manual_outbox','ACTIVE','camoufox',?,?)`, brandID, ts, ts)
}

func addPost(t *testing.T, s *Store, id, variant, status string) {
	t.Helper()
	ts := FormatTime(time.Now())
	if _, err := s.writer.Exec(`INSERT INTO publications(id,variant_id,account_id,platform,scheduled_at,status,created_at,updated_at)
 VALUES(?,?,'acc_d','youtube',?,?,?,?)`, id, variant, ts, status, ts, ts); err != nil {
		t.Fatal(err)
	}
}

func count(t *testing.T, s *Store, query string, args ...any) (n int) {
	t.Helper()
	if err := s.writer.QueryRow(query, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

const storyJSON = `{"hook_text":"Hook","shot_ids":[],"scenes":[]}`

func TestDeleteVideoKeepsHistoryAndFreesTheSlot(t *testing.T) {
	s, b := openTopicStore(t)
	ctx, now := context.Background(), time.Now()
	seedDelivery(t, s, b.ID)
	topic, err := s.CreateTopic(ctx, b.ID, "Delete", nil, now)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for range 3 {
		v, err := s.CreateTopicVideo(ctx, topic, "Hook", storyJSON, now)
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, v.ID)
	}
	addPost(t, s, "pub_out", ids[0], "EXPORTED")
	addPost(t, s, "pub_live", ids[1], "PUBLISHED")

	gone, err := s.DeleteVideo(ctx, ids[0])
	if err != nil || len(gone.Videos) != 1 || len(gone.Videos[0].Packages) != 1 || gone.Videos[0].Packages[0].ID != "pub_out" {
		t.Fatalf("an exported package must go with the video: %+v %v", gone, err)
	}
	if count(t, s, `SELECT count(*) FROM publications WHERE id='pub_out'`)+count(t, s, `SELECT count(*) FROM variants WHERE id=?`, ids[0]) != 0 {
		t.Fatal("rows are still there")
	}
	if _, err := s.DeleteVideo(ctx, ids[0]); !errors.Is(err, ErrItemMissing) {
		t.Fatalf("second delete: %v", err)
	}
	if _, err := s.DeleteVideo(ctx, ids[1]); !errors.Is(err, ErrKeepHistory) {
		t.Fatalf("a published video must stay: %v", err)
	}
	// The next video must not take a slot that is still occupied.
	if _, err := s.CreateTopicVideo(ctx, topic, "Hook 2", storyJSON, now); err != nil {
		t.Fatalf("a new video after a deletion: %v", err)
	}
	if _, err := s.writer.Exec(`UPDATE variants SET status='RENDERING' WHERE id=?`, ids[2]); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DeleteVideo(ctx, ids[2]); !errors.Is(err, ErrItemBusy) {
		t.Fatalf("a rendering video: %v", err)
	}
	if n := count(t, s, `SELECT count(*) FROM pragma_foreign_key_check`); n != 0 {
		t.Fatalf("broken references: %d", n)
	}
}

func TestDeleteVideoRefusesAnythingThatMayBeOnThePlatform(t *testing.T) {
	for name, change := range map[string]string{
		"action required": `UPDATE publications SET status='ACTION_REQUIRED'`,
		"commit point":    `UPDATE publications SET commit_point_reached=1`,
		"external id":     `UPDATE publications SET external_post_id='x'`,
		"post url":        `UPDATE publications SET post_url='https://e.test/1'`,
	} {
		t.Run(name, func(t *testing.T) {
			s, b := openTopicStore(t)
			seedDelivery(t, s, b.ID)
			topic, _ := s.CreateTopic(context.Background(), b.ID, "T", nil, time.Now())
			v, err := s.CreateTopicVideo(context.Background(), topic, "Hook", storyJSON, time.Now())
			if err != nil {
				t.Fatal(err)
			}
			addPost(t, s, "pub_x", v.ID, "EXPORTED")
			if _, err := s.writer.Exec(change); err != nil {
				t.Fatal(err)
			}
			if _, err := s.DeleteVideo(context.Background(), v.ID); !errors.Is(err, ErrKeepHistory) {
				t.Fatalf("got %v", err)
			}
		})
	}
}

func TestDeleteTopicIsAllOrNothing(t *testing.T) {
	s, b := openTopicStore(t)
	ctx, now := context.Background(), time.Now()
	seedDelivery(t, s, b.ID)
	topic, _ := s.CreateTopic(ctx, b.ID, "Gone", nil, now)
	if _, err := s.InsertTopicShots(ctx, topic.ID, []TopicShot{{FilePath: "a.mp4", ThumbPath: "a.jpg", DurationMs: 3000}}, now); err != nil {
		t.Fatal(err)
	}
	draft, err := s.CreateTopicVideo(ctx, topic, "One", storyJSON, now)
	if err != nil {
		t.Fatal(err)
	}
	live, err := s.CreateTopicVideo(ctx, topic, "Two", storyJSON, now)
	if err != nil {
		t.Fatal(err)
	}
	addPost(t, s, "pub_live", live.ID, "PUBLISHED")
	if _, err := s.DeleteTopic(ctx, topic.ID); !errors.Is(err, ErrKeepHistory) {
		t.Fatalf("a topic with a published video: %v", err)
	}
	if count(t, s, `SELECT count(*) FROM variants WHERE id=?`, draft.ID) != 1 {
		t.Fatal("a refused deletion must change nothing")
	}
	if _, err := s.writer.Exec(`DELETE FROM publication_snapshot; DELETE FROM publications`); err != nil {
		t.Fatal(err)
	}
	gone, err := s.DeleteTopic(ctx, topic.ID)
	if err != nil || len(gone.Videos) != 2 || len(gone.Shots) != 1 {
		t.Fatalf("%+v %v", gone, err)
	}
	for _, table := range []string{"topics", "topic_shots", "topic_angles", "variants", "source_clips", "sources"} {
		if n := count(t, s, `SELECT count(*) FROM `+table); n != 0 {
			t.Errorf("%s keeps %d rows", table, n)
		}
	}
}

func TestDeletedDonorVideoIsRemembered(t *testing.T) {
	s, b := openTopicStore(t)
	ctx, now := context.Background(), time.Now()
	src, _, err := s.AddOrGetSource(ctx, "https://www.youtube.com/watch?v=donordonor1", now)
	if err != nil {
		t.Fatal(err)
	}
	clip, _, err := s.CreateOrGetClip(ctx, SourceClip{SourceID: src.ID, EndMs: 20000, RecipeID: "r"}, now)
	if err != nil {
		t.Fatal(err)
	}
	v, _, err := s.CreateOrGetVariant(ctx, Variant{ClipID: clip.ID, BrandID: b.ID, RecipeID: "r", Language: "en-US"}, now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.DeleteVideo(ctx, v.ID); err != nil {
		t.Fatal(err)
	}
	pairs, err := s.RemovedVideos(ctx, src.ID)
	if err != nil || len(pairs) != 1 || pairs[0] != [2]string{clip.ID, b.ID} {
		t.Fatalf("%v %v", pairs, err)
	}
	if _, err := s.DeleteSource(ctx, src.ID); err != nil {
		t.Fatal(err)
	}
	if n := count(t, s, `SELECT (SELECT count(*) FROM sources)+(SELECT count(*) FROM source_clips)+(SELECT count(*) FROM removed_videos)`); n != 0 {
		t.Fatalf("%d rows left", n)
	}
}
