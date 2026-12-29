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

// TestRevisionRealCheck returns a version made by the real voice and montage. The usual check with ffmpeg has to look
// at the returned file, and only after it a person may approve this very file for a delivery.
func TestRevisionRealCheck(t *testing.T) {
	if os.Getenv("FARMS_MEDIA_SMOKE") != "1" {
		t.Skip("set FARMS_MEDIA_SMOKE=1 to return a real version")
	}
	t.Setenv("UV_OFFLINE", "1")
	t.Setenv("FFMPEG_ENCODER", "libx264")
	s, call := newcomer(t)
	if err := os.RemoveAll(filepath.Join(s.opts.Root, "config")); err != nil {
		t.Fatal(err)
	}
	soakRoot(t, s.opts.Root)
	ctx, store := context.Background(), s.opts.Store
	b := &revBench{t: t, s: s, store: store, root: s.opts.Root, h: s.Handler()}
	idle := func(what string) {
		t.Helper()
		for end := time.Now().Add(5 * time.Minute); s.run.isRunning(); time.Sleep(100 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatal(what, "не завершується")
			}
		}
		if e := s.run.snapshot(); e.Error != "" {
			t.Fatal(what, e.Error)
		}
	}
	call("PUT", "", map[string]any{"pc_seen": true}, 200)
	call("POST", "/brand", map[string]any{"name": "Перший", "language": "uk-UA"}, 200)
	sample := firstRunSample("uk-UA")
	call("PUT", "", map[string]any{"title": sample[0], "text": sample[1]}, 200)
	call("POST", "/make", map[string]any{}, 202)
	idle("монтаж")
	var id string
	if err := store.Reader().QueryRow("SELECT id FROM variants WHERE status='REVIEW_BUFFER'").Scan(&id); err != nil {
		t.Fatal(err)
	}
	look := func() (db.RevisionRow, string) {
		t.Helper()
		row, err := store.RevisionRow(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		return row, db.FileSHA256(row.Video)
	}
	first, firstSum := look()
	rev := b.keep(id)

	b.exec("INSERT INTO studio_brand_settings(brand_id,voice_rate_pct,updated_at) SELECT brand_id,6,'t' FROM variants WHERE id=? ON CONFLICT(brand_id) DO UPDATE SET voice_rate_pct=6", id)
	v, err := store.GetVariantView(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if rec := do(t, b.h, "POST", "/api/studio/remount", map[string]any{"variant_id": id, "revision": pipeline.RemountRevision(v)}, nil); rec.Code != 202 {
		t.Fatal(rec.Code, rec.Body)
	}
	idle("перемонтаж")
	if second, sum := look(); sum == firstSum || second.Status != "REVIEW_BUFFER" {
		t.Fatal("другу версію не зроблено", second.Status)
	}

	b.restore(id, rev, b.list(id).Seen, 200)
	idle("перевірка")
	back, sum := look()
	if sum != firstSum || back.Script != first.Script || back.Manifest != first.Manifest || back.Status != "REVIEW_BUFFER" {
		t.Fatalf("повернулася інша версія: %s %s", back.Status, sum)
	}
	d, err := store.VideoDecision(ctx, id)
	if err != nil || d == nil || d.Video != firstSum {
		t.Fatal("перевірено не той файл", d, err)
	}
	if err := store.ApproveReviewed(ctx, id, time.Now(), true, d.ID); err != nil {
		t.Fatal(err)
	}
	send := db.Delivery{VariantID: id, Platform: "youtube", VideoPath: back.Video}
	if err := store.CheckDelivery(ctx, send, time.Now()); err != nil {
		t.Fatal("схвалену версію не можна доставити:", err)
	}
	if err := os.WriteFile(back.Video, []byte("another film"), 0o600); err != nil {
		t.Fatal(err)
	}
	if store.CheckDelivery(ctx, send, time.Now()) == nil {
		t.Fatal("підмінений файл пропущено до доставки")
	}
}
