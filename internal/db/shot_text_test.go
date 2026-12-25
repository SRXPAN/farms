package db

import (
	"context"
	"testing"
	"time"
)

func TestShotHintsDoNotChangeVerdicts(t *testing.T) {
	st, b := openTopicStore(t)
	ctx, now := context.Background(), time.Now()
	topic, err := st.CreateTopic(ctx, b.ID, "New media", nil, now)
	if err != nil {
		t.Fatal(err)
	}
	other, err := st.CreateTopic(ctx, b.ID, "Clone", nil, now)
	if err != nil {
		t.Fatal(err)
	}
	h := &ShotTextHint{Label: "captions", Frames: 3, Hits: 2, Boxes: [][4]int{{1, 701, 803, 956}}}
	raw := TopicShot{SourceURL: "https://example.test/a", DurationMs: 3010, FilePath: "clip.mp4", ThumbPath: "clip.jpg", TextHint: h}
	rows, err := st.InsertTopicShots(ctx, topic.ID, []TopicShot{raw, {DurationMs: 2100, FilePath: "old.mp4", ThumbPath: "old.jpg"}}, now)
	if err != nil || len(rows) != 2 {
		t.Fatal(err, rows)
	}
	if err = st.MarkTopicShot(ctx, rows[0].ID, true); err != nil {
		t.Fatal(err)
	}
	raw.SharedFrom = rows[0].ID
	raw.TextHint = nil
	clones, err := st.InsertTopicShots(ctx, other.ID, []TopicShot{raw}, now)
	if err != nil || len(clones) != 1 || !clones[0].TextHint.Valid() {
		t.Fatal(clones, err)
	}
	old := rows[1]
	if err = st.MarkTopicShot(ctx, old.ID, false); err != nil {
		t.Fatal(err)
	}
	save := func(target, path string, hint *ShotTextHint) (int, error) {
		return st.SaveShotTextHints(ctx, target, map[string]string{old.ID: path}, map[string]*ShotTextHint{old.ID: hint})
	}
	if n, err := save(other.ID, old.ThumbPath, h); n != 0 || err != nil {
		t.Fatal(n, err)
	}
	if n, err := save(topic.ID, "stale.jpg", h); n != 0 || err != nil {
		t.Fatal(n, err)
	}
	if n, err := save(topic.ID, old.ThumbPath, &ShotTextHint{Label: "clear", Frames: 1, Hits: 1}); n != 0 || err == nil {
		t.Fatal(n, err)
	}
	if n, err := save(topic.ID, old.ThumbPath, h); n != 1 || err != nil {
		t.Fatal(n, err)
	}
	if n, err := save(topic.ID, old.ThumbPath, &ShotTextHint{Label: "clear", Frames: 3}); n != 0 || err != nil {
		t.Fatal(n, err)
	}
	sh, err := st.GetTopicShot(ctx, old.ID)
	if err != nil || !sh.Manual || sh.IsClean == nil || *sh.IsClean || !sh.TextHint.Valid() || sh.TextHint.Label != "captions" {
		t.Fatal(sh, err)
	}
	for _, bad := range []*ShotTextHint{nil, {Label: "hud", Frames: 1, Hits: 1}, {Label: "text", Frames: 2, Hits: 1, Boxes: [][4]int{{5, 4, 0, 1100}}}} {
		if bad.Valid() {
			t.Fatal(bad)
		}
	}
}
