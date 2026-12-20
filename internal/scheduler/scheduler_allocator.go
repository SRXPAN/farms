package scheduler

import (
	"context"

	"farms/internal/allocator"
)

// Use the latest Shield readings and commit before today's posts and clones.
// The store arbitrates the UTC day across scheduler restarts and other processes.
func (l *Loop) runAllocator(ctx context.Context) error {
	o := l.Options
	if o.Store == nil || o.DryRun {
		return nil
	}
	svc := allocator.Service{Store: o.Store, DefaultMode: o.Config.AllocatorMode}
	_, err := svc.RunDaily(ctx)
	return err
}
