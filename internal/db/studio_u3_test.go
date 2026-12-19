package db

import (
	"context"
	"testing"
	"time"
)

func TestStudioU3Operations(t *testing.T) {
	store, brand := openTopicStore(t)
	ctx := context.Background()
	now := time.Date(2026, 12, 19, 17, 0, 0, 0, time.UTC)

	got, err := store.GetStudioU3(ctx, brand.ID)
	if err != nil {
		t.Fatalf("get default: %v", err)
	}
	def := DefaultStudioU3()
	if got != def {
		t.Fatalf("defaults mismatch: got %+v want %+v", got, def)
	}

	want := def
	want.SubFont = "Inter-ExtraBold"
	want.SubSize = 72
	want.SubColor = "#FFFFFF"
	want.SubOutline = 5
	want.SubPosPct = 34
	want.CameraMotion = "zoom_in"
	want.YuNetCrop = false
	want.DuckDB = -16
	want.SFXFreqPct = 65
	want.RenderEncoder = "h264_amf"
	want.QCBlackStartSec = 0.6
	want.QCFreezeSec = 1.4
	want.QCLUFSMin = -22
	want.QCLUFSMax = -10
	want.QCAVSyncMs = 95
	want.QCDurMinSec = 18
	want.QCDurMaxSec = 75
	want.ShieldMinViews = 120

	if err := store.SetStudioU3(ctx, brand.ID, want, now); err != nil {
		t.Fatalf("set u3: %v", err)
	}
	got, err = store.GetStudioU3(ctx, brand.ID)
	if err != nil {
		t.Fatalf("get saved: %v", err)
	}
	if got != want {
		t.Fatalf("saved mismatch: got %+v want %+v", got, want)
	}

	for name, mutate := range map[string]func(*StudioU3){
		"color":  func(u *StudioU3) { u.SubColor = "white" },
		"lufs":   func(u *StudioU3) { u.QCLUFSMax = u.QCLUFSMin },
		"shield": func(u *StudioU3) { u.ShieldMinViews = 3 },
		"dur":    func(u *StudioU3) { u.QCDurMaxSec = u.QCDurMinSec },
	} {
		bad := want
		mutate(&bad)
		if err := bad.Validate(); err == nil {
			t.Fatalf("expected validation error for %s", name)
		}
	}

	topic, err := store.CreateTopic(ctx, brand.ID, "U3 Topic", nil, now)
	if err != nil {
		t.Fatalf("topic: %v", err)
	}
	v, err := store.CreateTopicVideo(ctx, topic, "Hook", `{"hook_text":"Hook","shot_ids":[],"scenes":[]}`, now)
	if err != nil {
		t.Fatalf("variant: %v", err)
	}
	if _, err := store.writer.ExecContext(ctx, `UPDATE variants SET status='REVIEW_BUFFER', qc_status='PASSED' WHERE id=?`, v.ID); err != nil {
		t.Fatalf("prep variant: %v", err)
	}
	if err := store.RejectVariantToQuarantine(ctx, v.ID, now); err != nil {
		t.Fatalf("reject: %v", err)
	}
	var status string
	if err := store.reader.QueryRowContext(ctx, `SELECT status FROM variants WHERE id=?`, v.ID).Scan(&status); err != nil {
		t.Fatalf("read status: %v", err)
	}
	if status != "QUARANTINE" {
		t.Fatalf("status=%q want QUARANTINE", status)
	}
}
