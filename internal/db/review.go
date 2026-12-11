package db

import (
	"context"
	"time"
)

// RejectVariant retains media and prevents rejecting an already queued or exported video.
func (s *Store) RejectVariant(ctx context.Context, id string, now time.Time) error {
	return s.updateVariantStep(ctx, `UPDATE variants SET status='QUARANTINE',error_code='CONTENT_REJECTED',
 error_reason='Відхилено вручну',updated_at=? WHERE id=? AND status IN ('REVIEW_BUFFER','READY')
 AND NOT EXISTS(SELECT 1 FROM publications WHERE variant_id=variants.id AND status!='SUPERSEDED') RETURNING id`, FormatTime(now), id)
}
