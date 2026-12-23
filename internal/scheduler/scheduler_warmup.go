package scheduler

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"farms/internal/db"
	"farms/internal/regions"
)

// Schedule readiness checks only. The device service owns the BUSY claim
// and records successful days separately from scheduled attempts.
func runWarmup(ctx context.Context, s *db.Store, clock func() time.Time, check func(context.Context, string) error) error {
	ids, err := s.WarmingDevices(ctx)
	if err != nil {
		return err
	}
	var problems []error
	for _, id := range ids {
		if err := ctx.Err(); err != nil {
			return err
		}
		o, err := s.Onboarding(ctx, id)
		if err != nil {
			problems = append(problems, err)
			continue
		}
		due, err := reserveWarmup(ctx, s, o, clock())
		if err == nil && due {
			err = check(ctx, id)
		}
		if err != nil {
			problems = append(problems, err)
		}
	}
	return errors.Join(problems...)
}

func reserveWarmup(ctx context.Context, s *db.Store, o db.Onboarding, now time.Time) (bool, error) {
	region, ok := regions.Lookup(o.Region)
	if !ok || region.Status != "active" || o.Stage != "warming_up" || !o.Managed || !o.Confirmed || o.Done >= o.Target {
		return false, nil
	}
	loc, err := time.LoadLocation(region.Timezone)
	if err != nil {
		return false, err
	}
	local := now.In(loc)
	if local.Hour() < 9 || local.Hour() >= 19 {
		return false, nil
	}
	day := local.Format(time.DateOnly)
	if o.Last != "" {
		last, err := db.ParseTime(o.Last)
		if err != nil || last.In(loc).Format(time.DateOnly) >= day {
			return false, err
		}
	}
	// Persist the attempt before probing so a failed check or daemon restart
	// cannot cause a second probe on the same local day.
	var claimed bool
	err = s.WithWriteTx(ctx, func(c *sql.Conn) error {
		result, err := c.ExecContext(ctx, `INSERT INTO runtime_state(key,value,updated_at)
 SELECT ?,?,? FROM android_devices WHERE id=? AND status='ONLINE' AND onboarding_stage='warming_up'
 AND onboarding_managed=1 AND manual_login_confirmed=1 AND geo_tag=? AND last_check_day<?
 ON CONFLICT(key) DO UPDATE SET value=excluded.value,updated_at=excluded.updated_at
 WHERE runtime_state.value<excluded.value`, "warmup_attempt:"+o.ID, day, db.FormatTime(now), o.ID, o.Region, day)
		if err != nil {
			return err
		}
		count, err := result.RowsAffected()
		claimed = count == 1
		return err
	})
	return claimed, err
}
