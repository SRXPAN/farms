package db

import (
	"context"
	"database/sql"
	"time"
)

type Health struct {
	ID, Status, Until string
	Streak            int
}

func (s *Store) Health(ctx context.Context, id string) ([]Health, error) {
	rows, err := s.reader.QueryContext(ctx, "SELECT id,health_status,coalesce(shield_until,''),zero_view_streak FROM platform_accounts WHERE ?='' OR id=? ORDER BY id", id, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Health
	for rows.Next() {
		var h Health
		if err = rows.Scan(&h.ID, &h.Status, &h.Until, &h.Streak); err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	if err = rows.Err(); err == nil && id != "" && len(out) == 0 {
		return nil, sql.ErrNoRows
	}
	return out, err
}

func (s *Store) ResetHealth(ctx context.Context, id string, now time.Time) error {
	return s.growthUpdate(ctx, `UPDATE platform_accounts SET health_status='HEALTHY',zero_view_streak=0,shield_until=NULL,shield_reset_at=? WHERE id=?`, FormatTime(now), id)
}

// Read the last three mature posts, including gaps. Never count an early or unavailable sample.
func (s *Store) CheckHealth(ctx context.Context, id string, limit int, now time.Time) ([]int64, error) {
	var triggered []int64
	err := s.WithWriteTx(ctx, func(c *sql.Conn) error {
		var status, until, reset string
		if err := c.QueryRowContext(ctx, "SELECT health_status,coalesce(shield_until,''),coalesce(shield_reset_at,'') FROM platform_accounts WHERE id=?", id).Scan(&status, &until, &reset); err != nil {
			return err
		}
		if status != "HEALTHY" {
			if until != "" && until <= FormatTime(now) {
				_, err := c.ExecContext(ctx, "UPDATE platform_accounts SET health_status='HEALTHY',zero_view_streak=0,shield_until=NULL,shield_reset_at=? WHERE id=?", FormatTime(now), id)
				return err
			}
			return nil
		}
		rows, err := c.QueryContext(ctx, `SELECT (SELECT views FROM publication_metrics m WHERE m.publication_id=p.id AND views IS NOT NULL
 AND julianday(m.collected_at)>=julianday(p.published_at)+1 ORDER BY collected_at DESC,m.id DESC LIMIT 1)
 FROM publications p WHERE account_id=? AND status='PUBLISHED' AND published_at<=? AND published_at>? ORDER BY published_at DESC,id DESC LIMIT 3`, id, FormatTime(now.Add(-24*time.Hour)), reset)
		if err != nil {
			return err
		}
		defer rows.Close()
		var low []int64
		for rows.Next() {
			var v sql.NullInt64
			if err = rows.Scan(&v); err != nil {
				return err
			}
			if !v.Valid || v.Int64 >= int64(limit) {
				break
			}
			low = append(low, v.Int64)
		}
		if err = rows.Err(); err != nil {
			return err
		}
		if err = rows.Close(); err != nil {
			return err
		}
		if len(low) == 3 {
			triggered = low
			status = "COOLDOWN"
			until = FormatTime(now.Add(48 * time.Hour))
		}
		_, err = c.ExecContext(ctx, "UPDATE platform_accounts SET health_status=?,zero_view_streak=?,shield_until=NULLIF(?,'') WHERE id=?", status, len(low), until, id)
		return err
	})
	return triggered, err
}
