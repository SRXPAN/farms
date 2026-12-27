package db

import (
	"context"
	"errors"
	"time"
)

// RejectVariant retains media and prevents rejecting an already queued or exported video.
func (s *Store) RejectVariant(ctx context.Context, id string, now time.Time) error {
	return s.updateVariantStep(ctx, `UPDATE variants SET status='QUARANTINE',error_code='CONTENT_REJECTED',
 error_reason='Відхилено вручну',updated_at=? WHERE id=? AND status IN ('REVIEW_BUFFER','READY')
 AND NOT EXISTS(SELECT 1 FROM publications WHERE variant_id=variants.id AND status!='SUPERSEDED') RETURNING id`, FormatTime(now), id)
}

// ReopenRender sends a finished video back to the montage with the same script. Its file, verdict and approval
// belong to the old montage, so they are forgotten. A planned or published video is never touched.
func (s *Store) ReopenRender(ctx context.Context, before Variant, now time.Time) error {
	err := s.updateVariantStep(ctx, `UPDATE variants SET status='MUTATED',storyboard_hold=0,qc_retry_count=0,
 video_path=NULL,cover_path=NULL,duration_sec=NULL,tts_duration_sec=NULL,qc_status='PENDING',qc_report='{}',render_manifest='{}',
 next_retry_at=NULL,retry_count=0,error_code=NULL,error_reason=NULL,updated_at=?
 WHERE id=? AND status IN ('REVIEW_BUFFER','READY') AND updated_at=? AND script_json=?
 AND NOT EXISTS(SELECT 1 FROM publications WHERE variant_id=variants.id AND status!='SUPERSEDED') RETURNING id`,
		FormatTime(now), before.ID, before.UpdatedAt, before.ScriptJSON)
	if errors.Is(err, errVariantState) {
		return errors.New("перемонтувати можна лише готове відео без запланованої публікації. Оновіть сторінку")
	}
	return err
}
