package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"time"
)

var (
	ErrDailyTokens = errors.New("LLM: денний ліміт токенів UTC")
	ErrVideoTokens = errors.New("LLM: ліміт токенів виробничого завдання")
	ErrCircuitOpen = errors.New("LLM: серія збоїв, провайдер на паузі до 15 хв")
	ErrMonthlyCap  = errors.New("місячний ліміт LLM досягнуто")
	ErrUnknownCost = errors.New("ліміт LLM: уточніть невідомі витрати")
)

// MoneyCap is the monthly limit in the terms of one request. A price is millionths of a dollar for one token.
type MoneyCap struct {
	Micro         int64 // the limit of the month
	Input, Output float64
	Prompt        int64 // the tokens of the request that are its text, the rest is the longest answer
}

// room refuses a request whose worst case does not fit. A request that is under way, or was cut off, costs its worst case too:
// two windows cannot spend the last dollar twice.
func (m MoneyCap) room(ctx context.Context, c *sql.Conn, now time.Time, tokens int64) error {
	var used, open int64
	start, end := monthBounds(now)
	if err := c.QueryRowContext(ctx, `SELECT (SELECT coalesce(sum(cost_micro),0) FROM llm_usage WHERE at>=?1 AND at<?2 AND local=0),
   (SELECT coalesce(sum(tokens),0) FROM llm_reservations WHERE usage_id IS NULL AND day>=substr(?1,1,10) AND day<substr(?2,1,10))`, start, end).Scan(&used, &open); err != nil {
		return err
	}
	worst := float64(open)*max(m.Input, m.Output) + float64(m.Prompt)*m.Input + float64(max(0, tokens-m.Prompt))*m.Output
	if float64(used)+math.Ceil(worst) > float64(m.Micro) {
		return ErrMonthlyCap
	}
	return nil
}

// ReserveTokens is one BEGIN IMMEDIATE transaction, including across UI and CLI.
// Both ceilings cover one UTC day, so a job that keeps failing stops today and may try tomorrow.
// An interrupted or unmetered request keeps its full reservation, even on restart.
func (s *Store) ReserveTokens(ctx context.Context, now time.Time, job string, tokens, daily, video int64, money ...MoneyCap) (id int64, err error) {
	day := now.UTC().Format("2006-01-02")
	if job == "" || tokens < 1 || daily < 0 || video < 0 {
		return 0, ErrVideoTokens
	}
	err = s.WithWriteTx(ctx, func(c *sql.Conn) error {
		var dayUsed, jobUsed int64
		if err := c.QueryRowContext(ctx, `SELECT
   (SELECT coalesce(sum(tokens),0) FROM llm_reservations WHERE day=?),
   (SELECT coalesce(sum(tokens),0) FROM llm_reservations WHERE job=? AND day=?)`, day, job, day).Scan(&dayUsed, &jobUsed); err != nil {
			return err
		}
		if tokens > daily-dayUsed {
			return ErrDailyTokens
		}
		if tokens > video-jobUsed {
			return ErrVideoTokens
		}
		for _, m := range money {
			if err := m.room(ctx, c, now, tokens); err != nil {
				return err
			}
		}
		return c.QueryRowContext(ctx, `INSERT INTO llm_reservations(day,job,tokens) VALUES(?,?,?) RETURNING id`, day, job, tokens).Scan(&id)
	})
	return
}

func reconcileReservation(ctx context.Context, c *sql.Conn, usageID int64, u Usage) error {
	if u.Reservation == 0 {
		return nil
	}
	res, err := c.ExecContext(ctx, `UPDATE llm_reservations SET tokens=coalesce(?,tokens),usage_id=?
 WHERE id=? AND usage_id IS NULL`, u.BilledTokens, usageID, u.Reservation)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return errors.New("LLM: невідомий або закритий резерв")
	}
	return nil
}

// An expired circuit admits one probe. Its lease outlasts the endpoint timeout.
func (s *Store) CheckCircuit(ctx context.Context, key string, now time.Time) error {
	return s.WithWriteTx(ctx, func(c *sql.Conn) error {
		var until string
		err := c.QueryRowContext(ctx, "SELECT blocked_until FROM llm_circuits WHERE endpoint=?", key).Scan(&until)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil || until == "" {
			return err
		}
		if until > FormatTime(now) {
			return ErrCircuitOpen
		}
		_, err = c.ExecContext(ctx, "UPDATE llm_circuits SET blocked_until=? WHERE endpoint=?", FormatTime(now.Add(2*time.Minute)), key)
		return err
	})
}

func (s *Store) CircuitResult(ctx context.Context, key string, ok bool, limit int, now time.Time) (blocked bool, err error) {
	err = s.WithWriteTx(ctx, func(c *sql.Conn) error {
		if ok {
			_, err := c.ExecContext(ctx, "DELETE FROM llm_circuits WHERE endpoint=?", key)
			return err
		}
		var until string
		err := c.QueryRowContext(ctx, `INSERT INTO llm_circuits(endpoint,failures,blocked_until)
   VALUES(?1,1,CASE WHEN ?2<=1 THEN ?3 ELSE '' END)
   ON CONFLICT(endpoint) DO UPDATE SET failures=failures+1,
   blocked_until=CASE WHEN failures+1>=?2 OR blocked_until!='' THEN ?3 ELSE '' END
   RETURNING blocked_until`, key, limit, FormatTime(now.Add(15*time.Minute))).Scan(&until)
		blocked = until != ""
		return err
	})
	return
}

// LLMPaused reports that our own limits stopped the request. The job itself did not fail.
func LLMPaused(err error) bool {
	for _, stop := range []error{ErrDailyTokens, ErrVideoTokens, ErrCircuitOpen, ErrMonthlyCap, ErrUnknownCost} {
		if errors.Is(err, stop) {
			return true
		}
	}
	return false
}

// DeferJob returns a claimed job to its checkpoint until the pause is over. It keeps retry_count,
// so a budget stop can never push a healthy job into QUARANTINE.
func (s *Store) DeferJob(ctx context.Context, table EntityTable, id, active, reason string, now, until time.Time) error {
	calm, ok := calmCheckpoint(table, active)
	if !ok {
		return fmt.Errorf("немає спокійного чекпоінта для %s/%s", table, active)
	}
	return s.WithWriteTx(ctx, func(c *sql.Conn) error {
		res, err := c.ExecContext(ctx, fmt.Sprintf(`UPDATE %s SET status=?,next_retry_at=?,worker_boot_id=NULL,locked_at=NULL,
 error_code='TRANSIENT_ERROR',error_reason=?,updated_at=? WHERE id=? AND status=?`, string(table)),
			calm, FormatTime(until), reason, FormatTime(now), id, active)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n != 1 {
			return fmt.Errorf("конфлікт оновлення %s/%s", table, id)
		}
		return nil
	})
}
