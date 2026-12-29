package db

import (
	"cmp"
	"context"
	"errors"
	"strings"
	"time"
)

// RegisterAccount is CreateAccount for new channels. The automatic ID ends in five digits of the
// clock, which moves in 100 ns steps on Windows, so two channels of a brand could get the same one.
// Then the next digits are tried. An ID chosen by the caller is never replaced.
func (s *Store) RegisterAccount(ctx context.Context, a PlatformAccount, now time.Time) (PlatformAccount, error) {
	// CreateAccount fills an empty edge with the usual one.
	if cmp.Or(strings.TrimSpace(a.PostingWindowStart), "09:00") >= cmp.Or(strings.TrimSpace(a.PostingWindowEnd), "21:00") {
		return PlatformAccount{}, errors.New("завершення вікна має бути після початку")
	}
	created, err := s.CreateAccount(ctx, a, now)
	for try := 0; try < 20 && err != nil && strings.TrimSpace(a.ID) == "" && strings.Contains(err.Error(), "platform_accounts.id"); try++ {
		now = now.Add(7919 * time.Nanosecond)
		created, err = s.CreateAccount(ctx, a, now)
	}
	return created, err
}
