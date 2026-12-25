package db

import (
	"context"
	"testing"
	"time"
)

func TestShotOCRAgreementCountsOwnerVerdicts(t *testing.T) {
	s, b := openTopicStore(t)
	ctx, now := context.Background(), time.Now().UTC()
	topic, err := s.CreateTopic(ctx, b.ID, "OCR", nil, now)
	if err != nil {
		t.Fatal(err)
	}
	for i, row := range []struct {
		manual, clean int
		hint          any
	}{
		{1, 0, `{"label":"captions"}`}, {1, 0, `{"label":"clear"}`}, {1, 1, `{"label":"text"}`},
		{1, 1, `{"label":"clear"}`}, {1, 1, nil}, {0, 1, `{"label":"hud"}`},
	} {
		execSeed(t, s, `INSERT INTO topic_shots(id,topic_id,source_url,file_path,thumb_path,duration_ms,is_clean,manual,created_at,text_hint_json)
 VALUES(?,?, 'x', ?, '', 3000, ?, ?, ?, ?)`, "sh"+string(rune('a'+i)), topic.ID, "data/"+string(rune('a'+i))+".mp4", row.clean, row.manual, FormatTime(now), row.hint)
	}
	r, err := s.ShotOCRAgreement(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if r.Manual != 5 || r.BadWithText != 1 || r.BadClear != 1 || r.GoodWithText != 1 || r.GoodClear != 1 || r.Unscanned != 1 ||
		r.ScannedShots != 5 || r.Labels["hud"] != 1 {
		t.Fatalf("%+v", r)
	}
}
