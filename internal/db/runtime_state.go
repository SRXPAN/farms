package db

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"
)

// GetRuntimeState returns a persisted runtime key/value (such as autopilot_enabled).
func (s *Store) GetRuntimeState(ctx context.Context, key string) (string, bool, error) {
	key = strings.TrimSpace(key)
	if key == "" {
		return "", false, errors.New("empty runtime_state key")
	}
	var val string
	err := s.reader.QueryRowContext(ctx, `SELECT value FROM runtime_state WHERE key=?`, key).Scan(&val)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return val, true, nil
}

// SetRuntimeState upserts a persistent runtime key/value atomically.
func (s *Store) SetRuntimeState(ctx context.Context, key, value string, now time.Time) error {
	key = strings.TrimSpace(key)
	if key == "" {
		return errors.New("empty runtime_state key")
	}
	return s.WithWriteTx(ctx, func(c *sql.Conn) error {
		_, err := c.ExecContext(ctx, `
INSERT INTO runtime_state(key, value, updated_at) VALUES(?, ?, ?)
ON CONFLICT(key) DO UPDATE SET value=excluded.value, updated_at=excluded.updated_at`,
			key, value, FormatTime(now))
		return err
	})
}

// GraduateWarmupAccount promotes a WARMING_UP account to ACTIVE once its warmup window completes.
// A channel that ban recovery put into the warmup mission returns to its base mission in the same
// transaction (0025).
func (s *Store) GraduateWarmupAccount(ctx context.Context, accountID string, now time.Time) error {
	return s.WithWriteTx(ctx, func(c *sql.Conn) error {
		res, err := c.ExecContext(ctx, `
UPDATE platform_accounts
SET account_status='ACTIVE', updated_at=?
WHERE id=? AND account_status='WARMING_UP'`, FormatTime(now), accountID)
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil || n == 0 {
			return err
		}
		return EndWarmupOverlay(ctx, c, accountID, now)
	})
}
