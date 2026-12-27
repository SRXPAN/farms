package db

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"farms/internal/models"
)

// Automated quality control verdicts of a rendered video.
const (
	QCPending = "PENDING"
	QCPassed  = "PASSED"
	QCFailed  = "FAILED"
)

// CompleteVariantQC stores the verdict and the measured length, then moves VALIDATING -> READY
// (passed and approved automatically) or REVIEW_BUFFER. A failed video is never READY by itself
// and never permanently consumes a brand CTA rotation slot.
func (s *Store) CompleteVariantQC(ctx context.Context, id, verdict string, approve bool, report string, durationSec float64, now time.Time) (string, error) {
	target := string(models.VariantReviewBuffer)
	if approve && verdict == QCPassed {
		target = string(models.VariantReady)
	}
	err := s.WithWriteTx(ctx, func(conn *sql.Conn) error {
		var brandID string
		var ctaRotate, ctaCounted int
		if target == string(models.VariantReady) {
			var review bool
			if err := conn.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM variant_research WHERE variant_id=?1 UNION ALL SELECT 1 FROM variant_editorial WHERE variant_id=?1)", id).Scan(&review); err != nil {
				return err
			}
			if review {
				target = string(models.VariantReviewBuffer)
			}
		}
		qErr := conn.QueryRowContext(ctx, `
UPDATE variants
SET status = ?, qc_status = ?, qc_report = ?, duration_sec = COALESCE(NULLIF(?, 0), duration_sec),
    worker_boot_id = NULL, locked_at = NULL, error_code = NULL, error_reason = NULL, updated_at = ?
WHERE id = ? AND status = 'VALIDATING'
RETURNING brand_id, cta_rotate, cta_slot_counted`,
			target, verdict, report, durationSec, FormatTime(now), id).Scan(&brandID, &ctaRotate, &ctaCounted)
		if errors.Is(qErr, sql.ErrNoRows) {
			return errVariantState
		}
		if qErr != nil {
			return qErr
		}
		if verdict == QCPassed && ctaRotate == 1 && ctaCounted == 0 {
			if _, err := conn.ExecContext(ctx, `UPDATE brands SET cta_slot = cta_slot + 1 WHERE id = ?`, brandID); err != nil {
				return err
			}
			if _, err := conn.ExecContext(ctx, `UPDATE variants SET cta_slot_counted = 1 WHERE id = ?`, id); err != nil {
				return err
			}
		}
		return nil
	})
	return target, err
}
