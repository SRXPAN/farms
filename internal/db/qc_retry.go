package db

import (
	"context"
	"database/sql"
	"time"
)

// QueueQCRebuild releases only our current validation claim. The retry marker
// survives restarts until SaveRenderManifest replaces it with the new cut.
func (s *Store) QueueQCRebuild(ctx context.Context, id, boot, script, report string, now time.Time) (bool, error) {
	var queued bool
	err := s.WithWriteTx(ctx, func(c *sql.Conn) error {
		res, err := c.ExecContext(ctx, `UPDATE variants SET status='MUTATED',qc_retry_count=qc_retry_count+1,
 qc_status='PENDING',qc_report=?,script_json=?,render_manifest='{"qc_rebuild":true}',
 video_path=NULL,cover_path=NULL,duration_sec=NULL,tts_duration_sec=NULL,
 worker_boot_id=NULL,locked_at=NULL,next_retry_at=NULL,error_code=NULL,error_reason=NULL,updated_at=?
 WHERE id=? AND status='VALIDATING' AND worker_boot_id=? AND locked_at IS NOT NULL AND qc_retry_count<1
 AND storyboard_hold=0 AND EXISTS (SELECT 1 FROM brands b WHERE b.id=variants.brand_id AND b.qc_auto_retry=1)
 AND NOT EXISTS (SELECT 1 FROM publications p WHERE p.variant_id=variants.id AND p.status!='SUPERSEDED')`, report, script, FormatTime(now), id, boot)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		queued = n == 1
		if err != nil || queued {
			return err
		}
		// A stale worker must not fall through to CompleteVariantQC and
		// overwrite a new owner's validation with an obsolete report.
		var ours bool
		if err := c.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM variants
 WHERE id=? AND status='VALIDATING' AND worker_boot_id=? AND locked_at IS NOT NULL)`, id, boot).Scan(&ours); err != nil {
			return err
		}
		if !ours {
			return errVariantState
		}
		return nil
	})
	return queued, err
}
