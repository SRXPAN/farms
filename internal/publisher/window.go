package publisher

import (
	"context"
	"errors"
	"time"

	"farms/internal/db"
	"farms/internal/orchestrator"
)

// inWindow applies the channel's publishing hours at the moment of sending: the weekly grid set in
// the channel studio when there is one, otherwise the daily HH:MM window. Planning uses the same rule,
// so a slot moved by hand or delayed by a retry cannot go out in an hour the owner switched off.
func (s Service) inWindow(ctx context.Context, a db.PublisherAccount, now time.Time) error {
	mask, err := s.Store.GetPostingHours(ctx, a.ID)
	if err != nil {
		return err
	}
	if len(mask) == 168 {
		if !orchestrator.OpenHour(mask, now) {
			return errors.New("поза годинами публікації каналу")
		}
		return nil
	}
	if clock := now.Format("15:04"); clock < a.PostingWindowStart || clock >= a.PostingWindowEnd {
		return errors.New("поза вікном публікації")
	}
	return nil
}
