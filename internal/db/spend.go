package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

// Usage stores billable attempts only, never prompts, responses, keys, or endpoint URLs.
type Usage struct {
	Reservation          int64
	BilledTokens         *int64
	Brands               []string
	Job, VariantID       string // the video is unknown while its script is being written
	Model                string
	Input, Output, Micro *int64
	Local, Success       bool
	At                   time.Time
}

func (s *Store) CheckBudget(ctx context.Context, now time.Time, capMicro int64) error {
	start, end := monthBounds(now)
	var used, unknown int64
	err := s.reader.QueryRowContext(ctx, `SELECT coalesce(sum(cost_micro),0),count(*) FILTER(WHERE cost_micro IS NULL) FROM llm_usage
 WHERE at>=? AND at<? AND local=0`, start, end).Scan(&used, &unknown)
	if err != nil {
		return err
	}
	if unknown > 0 {
		return ErrUnknownCost
	}
	if used >= capMicro {
		return ErrMonthlyCap
	}
	return nil
}

// Spent is what the paid model has used: tokens of this UTC day, booked ones included, and money of this month.
type Spent struct {
	Day     int64 `json:"day_tokens"`
	Month   int64 `json:"month_micro"`
	Unknown int64 `json:"unknown"` // requests of this month without a known price
}

func (s *Store) Spent(ctx context.Context, now time.Time) (out Spent, err error) {
	start, end := monthBounds(now)
	err = s.reader.QueryRowContext(ctx, `SELECT (SELECT coalesce(sum(tokens),0) FROM llm_reservations WHERE day=?),
 coalesce(sum(cost_micro),0),count(*) FILTER(WHERE cost_micro IS NULL) FROM llm_usage WHERE at>=? AND at<? AND local=0`,
		now.UTC().Format("2006-01-02"), start, end).Scan(&out.Day, &out.Month, &out.Unknown)
	return
}

// Freeze cost allocation at call time. Never divide again when a new account is added.
func (s *Store) RecordUsage(ctx context.Context, u Usage) error {
	return s.WithWriteTx(ctx, func(c *sql.Conn) error {
		result, err := c.ExecContext(ctx, `INSERT INTO llm_usage(at,model,local,input_tokens,output_tokens,cost_micro,success,job,variant_id)
   VALUES(?,?,?,?,?,?,?,?,nullif(?,''))`, FormatTime(u.At), u.Model, u.Local, u.Input, u.Output, u.Micro, u.Success, u.Job, u.VariantID)
		if err != nil {
			return err
		}
		id, err := result.LastInsertId()
		if err != nil {
			return err
		}
		if err := reconcileReservation(ctx, c, id, u); err != nil {
			return err
		}
		var accounts []string
		if len(u.Brands) > 0 {
			args := make([]any, len(u.Brands))
			for i, b := range u.Brands {
				args[i] = b
			}
			rows, err := c.QueryContext(ctx, `SELECT id FROM platform_accounts WHERE account_status IN ('ACTIVE','WARMING_UP') AND brand_id IN (?`+strings.Repeat(",?", len(args)-1)+") ORDER BY id", args...)
			if err != nil {
				return err
			}
			for rows.Next() {
				var account string
				if err := rows.Scan(&account); err != nil {
					rows.Close()
					return err
				}
				accounts = append(accounts, account)
			}
			if err := errors.Join(rows.Err(), rows.Close()); err != nil {
				return err
			}
		}
		if len(accounts) == 0 {
			accounts = []string{""}
		}
		return allocate(ctx, c, id, accounts, u.Micro)
	})
}

func allocate(ctx context.Context, c *sql.Conn, id int64, accounts []string, total *int64) error {
	for i, a := range accounts {
		var share any
		if total != nil {
			n := int64(len(accounts))
			share = *total / n
			if int64(i) < *total%n {
				share = *total/n + 1
			}
		}
		if _, err := c.ExecContext(ctx, `INSERT INTO usage_share VALUES(?,?,?) ON CONFLICT(usage_id,account_id) DO UPDATE SET amount_micro=excluded.amount_micro`, id, a, share); err != nil {
			return err
		}
	}
	return nil
}

// SettleUsage is only for previously unknown provider charges checked against an invoice.
func (s *Store) SettleUsage(ctx context.Context, id, amount int64) error {
	if id < 1 || amount < 0 || amount > 10000000000 {
		return fmt.Errorf("invalid usage settlement")
	}
	return s.WithWriteTx(ctx, func(c *sql.Conn) error {
		res, err := c.ExecContext(ctx, `UPDATE llm_usage SET cost_micro=? WHERE id=? AND cost_micro IS NULL AND local=0`, amount, id)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n != 1 {
			return fmt.Errorf("usage already settled")
		}
		rows, err := c.QueryContext(ctx, "SELECT account_id FROM usage_share WHERE usage_id=?", id)
		if err != nil {
			return err
		}
		var accounts []string
		for rows.Next() {
			var a string
			if err = rows.Scan(&a); err != nil {
				rows.Close()
				return err
			}
			accounts = append(accounts, a)
		}
		if err = errors.Join(rows.Err(), rows.Close()); err != nil {
			return err
		}
		slices.Sort(accounts)
		return allocate(ctx, c, id, accounts, &amount)
	})
}

func monthBounds(now time.Time) (string, string) {
	u := now.UTC()
	start := time.Date(u.Year(), u.Month(), 1, 0, 0, 0, 0, time.UTC)
	return FormatTime(start), FormatTime(start.AddDate(0, 1, 0))
}
