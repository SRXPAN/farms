package db

import (
	"context"
	"errors"
	"testing"

	"farms/internal/models"
)

// A pass that slept past its lease comes back after another pass has taken the video. Nothing it says is written.
func TestALatePassWritesNothing(t *testing.T) {
	writes := map[string]struct {
		from string
		save func(context.Context, *Store) error
	}{
		"script": {"MUTATING", func(ctx context.Context, s *Store) error {
			return s.SaveVariantMutation(ctx, "v1", "late", `{"late":true}`, VideoCTA{}, decided)
		}},
		"render": {"RENDERING", func(ctx context.Context, s *Store) error {
			return s.SaveVariantRender(ctx, "v1", "late.mp4", "", 9, decided)
		}},
		"park": {"RENDERING", func(ctx context.Context, s *Store) error {
			return s.ParkVideo(ctx, "v1", `{"late":true}`, "late", decided)
		}},
		"failure": {"RENDERING", func(ctx context.Context, s *Store) error {
			_, err := s.RecordFailure(ctx, TableVariants, "v1", "RENDERING", models.CoreErrTransient, "late", decided)
			return err
		}},
		"advance": {"VALIDATING", func(ctx context.Context, s *Store) error {
			return s.AdvanceStatus(ctx, TableVariants, "v1", "VALIDATING", "REVIEW_BUFFER", decided)
		}},
	}
	row := func(f *decisionFarm) (out string) {
		f.t.Helper()
		if err := f.reader.QueryRow(`SELECT status||'|'||coalesce(worker_boot_id,'')||'|'||script_json||'|'||coalesce(video_path,'')||'|'||retry_count FROM variants WHERE id='v1'`).Scan(&out); err != nil {
			f.t.Fatal(err)
		}
		return out
	}
	for name, w := range writes {
		t.Run(name, func(t *testing.T) {
			f := newDecisionFarm(t)
			f.exec(`UPDATE variants SET status=?,worker_boot_id='new',locked_at=? WHERE id='v1'`, w.from, FormatTime(decided))
			before := row(&f)
			if err := w.save(Leased(context.Background(), "old"), f.Store); !errors.Is(err, ErrLeaseLost) || row(&f) != before {
				t.Fatal("the late pass has written", err, row(&f))
			}
			if err := w.save(Leased(context.Background(), "new"), f.Store); err != nil || row(&f) == before {
				t.Fatal("the owner cannot save", err)
			}
		})
	}
}
