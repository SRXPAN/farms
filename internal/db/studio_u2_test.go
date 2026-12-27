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
	other, _, err := store.AddOrGetSource(ctx, "https://www.youtube.com/watch?v=9bZkp7q19f0", now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.writer.ExecContext(ctx, `UPDATE sources SET status='FAILED', error_reason='bad' WHERE id=?`, other.ID); err != nil {
		t.Fatal(err)
	}
	// Bulk actions change only the listed IDs (what the studio shows), never other failed rows.
	if n, err := store.RetryFailedSources(ctx, nil, now); err != nil || n != 0 {
		t.Fatalf("an empty list must change nothing: n=%d err=%v", n, err)
	}
	if n, err := store.RetryFailedSources(ctx, []string{src.ID}, now); err != nil || n != 1 {
		t.Fatalf("retry failed: n=%d err=%v", n, err)
	}
	if _, err := store.writer.ExecContext(ctx, `UPDATE sources SET status='QUARANTINE' WHERE id=?`, src.ID); err != nil {
		t.Fatal(err)
	}
	if n, err := store.DeleteFailedSources(ctx, []string{src.ID}); err != nil || n != 1 {
		t.Fatalf("delete failed: n=%d err=%v", n, err)
	}
	var left string
	if err := store.reader.QueryRowContext(ctx, `SELECT status FROM sources WHERE id=?`, other.ID).Scan(&left); err != nil || left != "FAILED" {
		t.Fatalf("an unlisted source must stay untouched: %q %v", left, err)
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

	// 3. A saved inline draft drops the old media and only the explicit render releases it.
	v, err := store.CreateTopicVideo(ctx, topic, "Hook", `{"hook_text":"Hook","shot_ids":["`+s1.ID+`"],"scenes":[{"narration":"Old text"}]}`, now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.writer.ExecContext(ctx, `UPDATE variants SET status='READY',video_path='old.mp4',cover_path='old.jpg',
 duration_sec=39,tts_duration_sec=38,qc_status='PASSED',qc_report='ok',qc_retry_count=1 WHERE id=?`, v.ID); err != nil {
		t.Fatal(err)
	}
	before, err := store.GetVariantView(ctx, v.ID)
	if err != nil {
		t.Fatal(err)
	}
	save := func() error {
		return store.SaveStoryboard(ctx, before.Variant, topic.ID, []string{s2.ID}, `{"shot_ids":["`+s2.ID+`"],"scenes":[{"narration":"Updated"}]}`, "Hook", true, nil, now)
	}
	if err = save(); err != nil {
		t.Fatal(err)
	}
	after, err := store.GetVariantView(ctx, v.ID)
	if err != nil || after.Status != "MUTATED" || !after.StoryboardHold || after.QCStatus != QCPending || after.QCReport != "{}" ||
		after.RenderManifest != "{}" || after.VideoPath != nil || after.CoverPath != nil || after.DurationSec != nil || after.TTSDurationSec != nil {
		t.Fatalf("unsafe draft: %+v %v", after, err)
	}
	if save() == nil || store.ApproveVariantWithForce(ctx, v.ID, now, true) == nil {
		t.Fatal("stale edit or unrendered approval accepted")
	}
	if ok, err := store.ClaimJob(ctx, TableVariants, v.ID, "MUTATED", "RENDERING", "old-pass", now); ok || err != nil {
		t.Fatal("an earlier pass took the new draft", err)
	}
	if _, _, err = store.ScheduleReadyPublication(ctx, Publication{VariantID: v.ID}, before.Variant, now); err != errVariantState {
		t.Fatalf("stale scheduler must fail before insertion: %v", err)
	}
	if _, err = store.writer.ExecContext(ctx, `UPDATE variants SET status='REVIEW_BUFFER',storyboard_hold=0,video_path='old.mp4' WHERE id=?`, v.ID); err != nil {
		t.Fatal(err)
	}
	for _, force := range []bool{false, true} {
		if store.ApproveVariantWithForce(ctx, v.ID, now, force) == nil {
			t.Fatal("PENDING review approved", force)
		}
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
