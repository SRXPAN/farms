package tracker

import (
	"context"
	"errors"
	"time"

	"farms/internal/db"
)

// SyncSummary reports the cursor progression and event count from one SyncWithSummary run.
type SyncSummary struct {
	Origin    string
	BeforeSeq int64
	AfterSeq  int64
	Pulled    int
}

// Sync pulls mirrored tracker events up to the bounded 50-page limit.
func (t Client) Sync(ctx context.Context, s *db.Store) error {
	_, err := t.SyncWithSummary(ctx, s)
	return err
}

// SyncWithSummary pulls mirrored tracker events in bounded pages (up to 50 pages) and returns
// the cursor range and total events pulled.
func (t Client) SyncWithSummary(ctx context.Context, s *db.Store) (sum SyncSummary, err error) {
	if t.Origin == "" {
		return sum, nil
	}
	sum.Origin = t.Origin
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	defer func() {
		if err != nil {
			recovery, done := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
			defer done()
			err = errors.Join(err, s.TrackerFailed(recovery, t.Origin))
		}
	}()
	for i := 0; i < 50; i++ {
		after, cErr := s.TrackerCursor(ctx, t.Origin)
		if cErr != nil {
			return sum, cErr
		}
		if i == 0 {
			sum.BeforeSeq = after
			sum.AfterSeq = after
		}
		p, rErr := t.read(ctx, after)
		if rErr != nil {
			return sum, rErr
		}
		if mErr := s.MirrorPage(ctx, t.Origin, after, p.Events, p.More, time.Now()); mErr != nil {
			return sum, mErr
		}
		sum.Pulled += len(p.Events)
		if n := len(p.Events); n > 0 {
			sum.AfterSeq = p.Events[n-1].Seq
		}
		if !p.More {
			return sum, nil
		}
	}
	return sum, errors.New("tracker: понад 5000 подій, потрібен наступний збір")
}
