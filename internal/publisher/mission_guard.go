package publisher

import (
	"context"
	"errors"
	"fmt"

	"farms/internal/db"
)

// guard runs the channel isolation guard (db.PublicationGuard) before a submission. blocked means the
// item must be skipped: the guard held it (banned channel, burned proxy) or rejected it to manual
// review (another brand, language or target list). err carries the reason for an explicit
// publication, or a database failure. Dry runs never write. A Meta container that is already being
// published (PUBLISHING) is finished as before: it is not a new submission.
func (s Service) guard(ctx context.Context, p db.PublicationDetail, o Options) (blocked bool, err error) {
	if p.Status == "PUBLISHING" {
		return false, nil
	}
	v, err := s.Store.PublicationGuard(ctx, p.ID, s.now(), !o.DryRun)
	switch {
	case err != nil:
		return true, fmt.Errorf("%s · перевірка каналу: %w", p.ID, err)
	case v.Allow:
		return false, nil
	case o.Publication != "":
		return true, errors.New(v.Reason)
	}
	return true, nil
}
