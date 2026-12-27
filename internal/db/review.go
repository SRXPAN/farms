package db

import (
	"context"
	"database/sql"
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

// ReopenCheck sends the same finished file to be checked once more: after its sources or its rights changed, after a
// check without the reviewer, or for a video made before the check existed. The approval belongs to the old check.
func (s *Store) ReopenCheck(ctx context.Context, before Variant, now time.Time) error {
	err := s.updateVariantStep(ctx, `UPDATE variants SET status='RENDERED',qc_status='PENDING',next_retry_at=NULL,retry_count=0,error_code=NULL,error_reason=NULL,updated_at=?
 WHERE id=? AND status IN ('REVIEW_BUFFER','READY') AND updated_at=? AND script_json=? AND coalesce(video_path,'')!='' AND storyboard_hold=0
 AND NOT EXISTS(SELECT 1 FROM publications WHERE variant_id=variants.id AND status!='SUPERSEDED') RETURNING id`,
		FormatTime(now), before.ID, before.UpdatedAt, before.ScriptJSON)
	if errors.Is(err, errVariantState) {
		return errors.New("перевірити можна лише готове відео без запланованої публікації. Оновіть сторінку")
	}
	return err
}

// KeepInReview takes an approved video back, so nothing is planned until a person approves it again. A video that
// already waits simply keeps waiting.
func (s *Store) KeepInReview(ctx context.Context, id string, now time.Time) error {
	return s.WithWriteTx(ctx, func(c *sql.Conn) error {
		res, err := c.ExecContext(ctx, `UPDATE variants SET status='REVIEW_BUFFER',updated_at=? WHERE id=? AND status IN ('READY','REVIEW_BUFFER')
 AND NOT EXISTS(SELECT 1 FROM publications WHERE variant_id=variants.id AND status!='SUPERSEDED')`, FormatTime(now), id)
		if err := affected(res, err, "це відео вже заплановане або ще не готове"); err != nil {
			return err
		}
		_, err = c.ExecContext(ctx, "UPDATE video_decisions SET approval='' WHERE id=(SELECT max(id) FROM video_decisions WHERE variant_id=?)", id)
		return err
	})
}
