package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"farms/internal/models"
)

type ChannelPL struct {
	ID          string   `json:"id"`
	Handle      string   `json:"handle"`
	Platform    string   `json:"platform"`
	Posts       int      `json:"posts"`
	Views       int64    `json:"views"`
	CTA         int      `json:"cta"`
	Tracked     int      `json:"tracked"`
	Clicks      int64    `json:"clicks"`
	Conversions int      `json:"conversions"`
	Pending     int64    `json:"pending_cents"`
	Refunds     int      `json:"refunds"`
	CPA         int64    `json:"cpa_cents"`
	Payout      int64    `json:"payout_cents"`
	RPM         *float64 `json:"rpm_usd"`
	Proxy       *int64   `json:"proxy_cents"`
	Fixed       *int64   `json:"fixed_cents"`
	API         int64    `json:"api_micro"`
	Unknown     int      `json:"unknown_api"`
	Stale       int      `json:"stale"`
	Profit      *int64   `json:"profit_micro"`
	ROI         *float64 `json:"roi"`
}

type Charge struct {
	ID      int64  `json:"id"`
	At      string `json:"at"`
	Model   string `json:"model"`
	Input   *int64 `json:"input"`
	Output  *int64 `json:"output"`
	Success bool   `json:"success"`
}

type Economics struct {
	Month       string      `json:"month"`
	Input       int64       `json:"input"`
	Output      int64       `json:"output"`
	Calls       int64       `json:"calls"`
	Unknown     int64       `json:"unknown"`
	API         int64       `json:"api_micro"`
	Unallocated int64       `json:"unallocated_micro"`
	Unmatched   int64       `json:"unmatched"`
	LastSync    string      `json:"last_sync"`
	Stale       int         `json:"stale"`
	Accounts    []ChannelPL `json:"accounts"`
	Unpriced    []Charge    `json:"unpriced"`
}

func validMonth(month string) bool {
	d, err := time.Parse("2006-01", month)
	return err == nil && d.Year() >= 2020 && month <= time.Now().UTC().Format("2006-01")
}

func (s *Store) SetRate(ctx context.Context, id, month string, proxy, fixed int64) error {
	if !models.IsValidSafeID(id) || !validMonth(month) || proxy < 0 || fixed < 0 || proxy > 100000000 || fixed > 100000000 {
		return fmt.Errorf("invalid rate")
	}
	return s.WithWriteTx(ctx, func(c *sql.Conn) error {
		_, err := c.ExecContext(ctx, `INSERT INTO account_rates VALUES(?,?,?,?) ON CONFLICT(account_id,month)
   DO UPDATE SET proxy_cents=excluded.proxy_cents,fixed_cents=excluded.fixed_cents`, id, month, proxy, fixed)
		return err
	})
}

func (s *Store) BookRevenue(ctx context.Context, id, month, ref string, cents int64) error {
	if !models.IsValidSafeID(id) || !models.IsValidSafeID(ref) || !validMonth(month) || cents == 0 || cents > 100000000 || cents < -100000000 {
		return fmt.Errorf("invalid payout")
	}
	return s.WithWriteTx(ctx, func(c *sql.Conn) error {
		res, err := c.ExecContext(ctx, `INSERT INTO platform_revenue VALUES(?,?,?,?) ON CONFLICT(account_id,reference)
   DO UPDATE SET month=excluded.month WHERE cents=excluded.cents AND month=excluded.month`, id, ref, month, cents)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n != 1 {
			return errors.New("payout reference conflict")
		}
		return nil
	})
}

const channelReport = `WITH
 public AS (SELECT * FROM publications WHERE status='PUBLISHED' AND studio_visibility='public' AND published_at<?2),
 pub AS (SELECT account_id,count(*) posts,sum(ps.cta) cta,count(redirect_slug) tracked
  FROM public p JOIN publication_snapshot ps ON ps.publication_id=p.id WHERE published_at>=?1 GROUP BY account_id),
 pub_views AS (SELECT p.account_id,sum(m.views) views
  FROM public p JOIN publication_metrics m ON m.id=(SELECT id FROM publication_metrics pm
   WHERE pm.publication_id=p.id AND pm.views IS NOT NULL ORDER BY pm.collected_at DESC,pm.id DESC LIMIT 1)
  WHERE p.published_at>=?1 GROUP BY p.account_id),
 lag AS (SELECT account_id,count(*) stale FROM public p LEFT JOIN tracker_cursor t ON t.origin=p.tracker_origin
  WHERE redirect_slug IS NOT NULL AND (t.synced_at IS NULL OR t.synced_at<?4 OR t.incomplete=1 OR t.synced_at<p.published_at)
  GROUP BY account_id),
 cash AS (SELECT p.account_id,sum(e.kind='click') clicks,sum(e.recognized_cents>0) sales,sum(e.recognized_cents<0) refunds,
  sum(e.recognized_cents) cents,sum(CASE WHEN e.status='pending' THEN e.amount_cents ELSE 0 END) pending
  FROM tracker_ledger e JOIN public p ON p.redirect_slug=e.slug AND p.tracker_origin=e.origin
  JOIN tracker_events click ON click.origin=e.origin AND click.kind='click' AND click.tx_id=e.click_id AND click.slug=e.slug
  WHERE e.occurred_at>=?1 AND e.occurred_at<?2 AND click.occurred_at>=p.published_at GROUP BY p.account_id),
 costs AS (SELECT account_id,sum(amount_micro) api,sum(amount_micro IS NULL) missing FROM usage_share u
  JOIN llm_usage l ON l.id=u.usage_id WHERE at>=?1 AND at<?2 GROUP BY account_id),
 payouts AS (SELECT account_id,sum(cents) revenue FROM platform_revenue WHERE month=?3 GROUP BY account_id)
 SELECT a.id,a.platform,a.handle,coalesce(posts,0),coalesce(pub_views.views,0),coalesce(cta,0),coalesce(tracked,0),coalesce(clicks,0),
 coalesce(sales,0),coalesce(pending,0),coalesce(refunds,0),coalesce(cents,0),coalesce(revenue,0),r.proxy_cents,r.fixed_cents,
 coalesce(api,0),coalesce(missing,0),coalesce(stale,0)
 FROM platform_accounts a
 LEFT JOIN pub ON pub.account_id=a.id LEFT JOIN pub_views ON pub_views.account_id=a.id LEFT JOIN cash ON cash.account_id=a.id LEFT JOIN lag ON lag.account_id=a.id
 LEFT JOIN costs ON costs.account_id=a.id LEFT JOIN payouts ON payouts.account_id=a.id
 LEFT JOIN account_rates r ON r.account_id=a.id AND r.month=(SELECT max(month) FROM account_rates WHERE account_id=a.id AND month<=?3)
 WHERE a.created_at<?2 OR posts>0 OR costs.account_id IS NOT NULL OR revenue IS NOT NULL OR cents IS NOT NULL
 ORDER BY a.platform,a.handle`

// Revenue by receipt date, API by call date, full monthly fixed costs. All dates in UTC.
func (s *Store) Economics(ctx context.Context, month string, now time.Time) (Economics, error) {
	if month == "" {
		month = now.UTC().Format("2006-01")
	}
	out := Economics{Month: month, Accounts: []ChannelPL{}, Unpriced: []Charge{}}
	t, err := time.Parse("2006-01", month)
	if err != nil || !validMonth(month) {
		return out, fmt.Errorf("invalid report month")
	}
	start, end := monthBounds(t)
	fresh := FormatTime(now.Add(-2 * time.Hour))
	if end < fresh {
		fresh = end
	}
	tx, err := s.reader.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	err = tx.QueryRowContext(ctx, `SELECT coalesce(sum(input_tokens),0),coalesce(sum(output_tokens),0),count(*),
 count(*) FILTER(WHERE cost_micro IS NULL),coalesce(sum(cost_micro),0),
 (SELECT coalesce(sum(amount_micro),0) FROM usage_share u JOIN llm_usage l ON u.usage_id=l.id WHERE l.at>=?1 AND l.at<?2 AND u.account_id=''),
 (SELECT count(*) FROM tracker_events e LEFT JOIN publications p ON p.redirect_slug=e.slug AND p.tracker_origin=e.origin
  WHERE p.id IS NULL AND e.occurred_at>=?1 AND e.occurred_at<?2),
 coalesce((SELECT max(synced_at) FROM tracker_cursor),''),
 (SELECT count(*) FROM tracker_cursor WHERE incomplete=1 OR synced_at<?3)
 FROM llm_usage WHERE at>=?1 AND at<?2`, start, end, fresh).Scan(&out.Input, &out.Output, &out.Calls, &out.Unknown, &out.API, &out.Unallocated, &out.Unmatched, &out.LastSync, &out.Stale)
	if err != nil {
		return out, err
	}
	rows, err := tx.QueryContext(ctx, channelReport, start, end, month, fresh)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var a ChannelPL
		if err := rows.Scan(&a.ID, &a.Platform, &a.Handle, &a.Posts, &a.Views, &a.CTA, &a.Tracked, &a.Clicks, &a.Conversions, &a.Pending, &a.Refunds, &a.CPA, &a.Payout, &a.Proxy, &a.Fixed, &a.API, &a.Unknown, &a.Stale); err != nil {
			return out, err
		}
		if a.Views > 0 {
			rpm := float64(a.CPA+a.Payout) * 10.0 / float64(a.Views)
			a.RPM = &rpm
		}
		if a.Proxy != nil && a.Fixed != nil && a.Unknown == 0 && a.Stale == 0 && out.Unmatched == 0 {
			cost := (*a.Proxy+*a.Fixed)*10000 + a.API
			profit := (a.CPA+a.Payout)*10000 - cost
			a.Profit = &profit
			if cost > 0 {
				roi := float64(profit) * 100 / float64(cost)
				a.ROI = &roi
			}
		}
		out.Accounts = append(out.Accounts, a)
	}
	if err = rows.Err(); err != nil {
		return out, err
	}
	charges, err := tx.QueryContext(ctx, `SELECT id,at,model,input_tokens,output_tokens,success FROM llm_usage
 WHERE at>=? AND at<? AND cost_micro IS NULL ORDER BY id LIMIT 100`, start, end)
	if err != nil {
		return out, err
	}
	defer charges.Close()
	for charges.Next() {
		var c Charge
		if err := charges.Scan(&c.ID, &c.At, &c.Model, &c.Input, &c.Output, &c.Success); err != nil {
			return out, err
		}
		out.Unpriced = append(out.Unpriced, c)
	}
	return out, charges.Err()
}
