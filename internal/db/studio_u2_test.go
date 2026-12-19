package db

import (
	"context"
	"testing"
	"time"
)

func TestStudioU2Operations(t *testing.T) {
	store, b := openTopicStore(t)
	ctx, now := context.Background(), time.Now().UTC()

	// 1. Failed source retry & clear
	src, _, err := store.AddOrGetSource(ctx, "https://www.youtube.com/watch?v=dQw4w9WgXcQ", now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.writer.ExecContext(ctx, `UPDATE sources SET status='FAILED', error_reason='bad' WHERE id=?`, src.ID); err != nil {
		t.Fatal(err)
	}
	if n, err := store.RetryFailedSources(ctx, now); err != nil || n != 1 {
		t.Fatalf("retry failed: n=%d err=%v", n, err)
	}
	if _, err := store.writer.ExecContext(ctx, `UPDATE sources SET status='QUARANTINE' WHERE id=?`, src.ID); err != nil {
		t.Fatal(err)
	}
	if n, err := store.DeleteFailedSources(ctx); err != nil || n != 1 {
		t.Fatalf("delete failed: n=%d err=%v", n, err)
	}

	// 2. Uploaded shot & pin exclusivity
	topic, err := store.CreateTopic(ctx, b.ID, "Test U2", nil, now)
	if err != nil {
		t.Fatal(err)
	}
	s1, err := store.InsertUploadedTopicShot(ctx, TopicShot{TopicID: topic.ID, SourceURL: "local://upload", FilePath: "data/a.mp4", DurationMs: 2500}, now)
	if err != nil {
		t.Fatal(err)
	}
	s2, err := store.InsertUploadedTopicShot(ctx, TopicShot{TopicID: topic.ID, SourceURL: "local://upload", FilePath: "data/b.mp4", DurationMs: 3000}, now.Add(time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if err := store.PinTopicShot(ctx, s1.ID, true); err != nil {
		t.Fatal(err)
	}
	if err := store.PinTopicShot(ctx, s2.ID, true); err != nil {
		t.Fatal(err)
	}
	pins, err := store.ShotPinMap(ctx, topic.ID)
	if err != nil || pins[s1.ID] || !pins[s2.ID] {
		t.Fatalf("expected only s2 pinned, got %v err=%v", pins, err)
	}

	// 3. Inline scene edit resets QC
	v, err := store.CreateTopicVideo(ctx, topic, "Hook", `{"hook_text":"Hook","shot_ids":["`+s1.ID+`"],"scenes":[{"narration":"Old text","mood":"neutral"}]}`, now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.writer.ExecContext(ctx, `UPDATE variants SET status='MUTATED', qc_status='PASSED', qc_report='ok' WHERE id=?`, v.ID); err != nil {
		t.Fatal(err)
	}
	if err := store.UpdateDraftScene(ctx, v.ID, 0, "Updated narration", s2.ID, now); err != nil {
		t.Fatal(err)
	}
	var qcStatus string
	if err := store.reader.QueryRowContext(ctx, `SELECT qc_status FROM variants WHERE id=?`, v.ID).Scan(&qcStatus); err != nil || qcStatus != "PENDING" {
		t.Fatalf("expected qc_status PENDING after scene edit, got %q err=%v", qcStatus, err)
	}

	// 4. LatestScriptUsage joins usage_share without brand_id column on llm_usage
	if _, err := store.writer.ExecContext(ctx, `INSERT INTO llm_usage(at, model, local, input_tokens, output_tokens, cost_micro, success) VALUES(?, 'gemini-test', 0, 100, 50, NULL, 1)`, FormatTime(now)); err != nil {
		t.Fatal(err)
	}
	u, err := store.LatestScriptUsage(ctx, b.ID)
	if err != nil || u == nil || u.InputTokens != 100 || u.OutputTokens != 50 || u.CostMicro != 0 {
		t.Fatalf("unexpected usage: %+v err=%v", u, err)
	}
}
