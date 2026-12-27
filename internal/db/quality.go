package db

import (
	"context"
	"time"
)

// Automated quality control verdicts of a rendered video.
const (
	QCPending = "PENDING"
	QCPassed  = "PASSED"
	QCFailed  = "FAILED"
)

// CompleteVariantQC ends the check of a video of the old route. A video by its genre or with checked sources has no
// decision here, so it always waits for a person.
func (s *Store) CompleteVariantQC(ctx context.Context, id, verdict string, approve bool, report string, durationSec float64, now time.Time) (string, error) {
	return s.CompleteReview(ctx, id, Completion{QC: verdict, Approve: approve, Report: report, Duration: durationSec}, now)
}
