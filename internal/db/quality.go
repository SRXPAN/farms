package db

import (
	"context"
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
// (passed and approved automatically) or REVIEW_BUFFER. A failed video is never READY by itself.
func (s *Store) CompleteVariantQC(ctx context.Context, id, verdict string, approve bool, report string, durationSec float64, now time.Time) (string, error) {
	target := string(models.VariantReviewBuffer)
	if approve && verdict == QCPassed {
		target = string(models.VariantReady)
	}
	err := s.updateVariantStep(ctx, `
UPDATE variants
SET status = ?, qc_status = ?, qc_report = ?, duration_sec = COALESCE(NULLIF(?, 0), duration_sec),
    worker_boot_id = NULL, locked_at = NULL, error_code = NULL, error_reason = NULL, updated_at = ?
WHERE id = ? AND status = 'VALIDATING' RETURNING id`, target, verdict, report, durationSec, FormatTime(now), id)
	return target, err
}
