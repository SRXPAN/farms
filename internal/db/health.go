package db

import (
	"context"
	"database/sql"
	"slices"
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
	return s.growthUpdate(ctx, `UPDATE platform_accounts SET health_status='HEALTHY',zero_view_streak=0,shield_until=NULL,shield_reason='RESET',reach_baseline=NULL,reach_threshold=NULL,shield_reset_at=? WHERE id=?`, FormatTime(now), id)
}

// CheckHealth compares three consecutive public posts to a non-overlapping baseline.
// Missing samples break a run. A suspected decline is advisory until it is corroborated.
func (s *Store) CheckHealth(ctx context.Context, id string, limit int, now time.Time) ([]int64, error) {
	var triggered []int64
	err := s.WithWriteTx(ctx, func(c *sql.Conn) error {
		var status, until, reset string
		if err := c.QueryRowContext(ctx, "SELECT health_status,coalesce(shield_until,''),coalesce(shield_reset_at,'') FROM platform_accounts WHERE id=?", id).Scan(&status, &until, &reset); err != nil {
			return err
		}
		if status == "COOLDOWN" {
			if until != "" && until <= FormatTime(now) {
				_, err := c.ExecContext(ctx, `UPDATE platform_accounts SET health_status='HEALTHY',zero_view_streak=0,shield_until=NULL,
     shield_reason='EXPIRED',shield_reset_at=? WHERE id=?`, FormatTime(now), id)
				return err
			}
			return nil
		}
		rows, err := c.QueryContext(ctx, `SELECT p.published_at,m.views,p.metrics_failures
   FROM publications p LEFT JOIN cohort_samples w ON w.publication_id=p.id AND w.hours=24
   LEFT JOIN publication_metrics m ON m.id=w.metric_id WHERE p.account_id=? AND p.status='PUBLISHED'
   AND p.studio_visibility='public' AND p.published_at<=? ORDER BY p.published_at DESC,p.id DESC LIMIT 23`, id, FormatTime(now.Add(-24*time.Hour)))
		if err != nil {
			return err
		}
		defer rows.Close()
		var recent []sql.NullInt64
		var base []int64
		collectorOK := true
		for rows.Next() {
			var ts string
			var value sql.NullInt64
			var failures int
			if err := rows.Scan(&ts, &value, &failures); err != nil {
				return err
			}
			if len(recent) < 3 && ts > reset {
				recent = append(recent, value)
				collectorOK = collectorOK && failures == 0
			} else if value.Valid {
				base = append(base, value.Int64)
			}
		}
		if err := rows.Err(); err != nil {
			return err
		}
		if err := rows.Close(); err != nil {
			return err
		}
		var median *int64
		threshold := int64(max(1, limit))
		if len(base) >= 4 {
			slices.Sort(base)
			m := base[len(base)/2]
			if len(base)%2 == 0 {
				lo := base[len(base)/2-1]
				m = lo + (m-lo)/2
			}
			median = &m
			// An established small channel is compared with itself, even below the startup floor.
			threshold = max(1, m/4)
		}
		var low []int64
		reason := "NORMAL"
		if len(recent) == 0 || median == nil {
			reason = "NO_BASELINE"
		}
		for _, v := range recent {
			if !v.Valid {
				reason = "MISSING_24H"
				break
			}
			if v.Int64 >= threshold {
				break
			}
			low = append(low, v.Int64)
		}
		status = "HEALTHY"
		until = ""
		if !collectorOK {
			reason = "COLLECTOR_ERROR"
		}
		if len(low) >= 2 && collectorOK {
			status = "SHADOWBAN_SUSPECTED"
			if median != nil {
				reason = "LOW_REACH"
			}
		}
		if len(low) == 3 && collectorOK && median != nil && *median > 0 {
			triggered = low
			status = "COOLDOWN"
			until = FormatTime(now.Add(48 * time.Hour))
		}
		_, err = c.ExecContext(ctx, `UPDATE platform_accounts SET health_status=?,zero_view_streak=?,shield_until=nullif(?,''),shield_reason=?,reach_baseline=?,reach_threshold=? WHERE id=?`, status, len(low), until, reason, median, threshold, id)
		return err
	})
	return triggered, err
}
