package scheduler

import (
	"context"
	"time"
)

// runCampaigns ends client campaigns whose deadline has passed, so their channels return to the base
// mission before today's publishing and allocation. Reaching the target is handled by the
// campaign_delivery trigger (0025) on the delivery itself.
func (l *Loop) runCampaigns(ctx context.Context, now time.Time) error {
	o := l.Options
	if o.Store == nil || o.DryRun {
		return nil
	}
	_, err := o.Store.ExpireCampaigns(ctx, now.UTC())
	return err
}
