package devices

import (
	"context"
	"errors"
	"time"

	"farms/internal/db"
	"farms/internal/regions"
)

// Warmup checks the already configured route and hardware without opening any app.
func (s *Service) Warmup(ctx context.Context, id string) error {
	return s.warmup(ctx, id, VerifyExit)
}

func (s *Service) warmup(ctx context.Context, id string, verify exitProbe) error {
	return s.withPhone(ctx, id, func(run *setupSession) error {
		o, err := s.Store.Onboarding(ctx, id)
		if err != nil {
			return err
		}
		if !o.Managed || !o.Confirmed || o.Stage != "warming_up" {
			return errors.New("потрібен етап щоденних перевірок після ручного входу")
		}
		region, ok := regions.Lookup(o.Region)
		if !ok || region.Status != "active" {
			return errors.New("неактивний регіон")
		}
		if o.Last != "" {
			last, err := db.ParseTime(o.Last)
			if err != nil {
				return err
			}
			loc, err := time.LoadLocation(region.Timezone)
			if err != nil {
				return err
			}
			if last.In(loc).Format(time.DateOnly) >= run.now.In(loc).Format(time.DateOnly) {
				return nil
			}
		}
		if raw, err := s.Config.Proxy(run.dev.ProxyEnvKey); err != nil || raw == "" {
			return errProxyConfig
		}
		if _, err = s.checkPhone(ctx, run, "warmup", verify); err != nil {
			run.lastError = err.Error()
			return err
		}
		_, _, _, end := s.initDefaults()
		return s.Store.CompleteWarmup(ctx, id, end)
	})
}
