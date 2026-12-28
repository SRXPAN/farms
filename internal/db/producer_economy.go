package db

import (
	"context"
	"errors"
	"time"
)

type ProducerEconomy struct {
	Month       string
	Accounts    []ProducerAccount
	BudgetCents int64
	Unallocated bool
}
type ProducerAccount struct {
	ID, Channel, Restriction                            string
	Confirmed, Pending, Refunds, Payout, Direct, Shared int64
	Unknown                                             int
	CostKnown                                           bool
	Videos                                              []ProducerVideo
	Current, Proposed                                   int
}
type ProducerVideo struct {
	ID                                          string
	Confirmed, Pending, Refunds, Direct, Shared int64
	Profit                                      *int64
	Tracked                                     bool
}

// Same receipt month and click attribution as channelReport. Keep all cash
// at account level, even if a sale was for an older or unaccepted video.
const producerVideoSQL = `WITH pub AS (
 SELECT * FROM publications WHERE account_id=?1 AND status='PUBLISHED' AND studio_visibility='public' AND published_at<?3
), cash AS (
 SELECT p.variant_id,sum(max(0,e.recognized_cents)) sales,sum(max(0,-e.recognized_cents)) refunds,
 sum(CASE WHEN e.status='pending' THEN e.amount_cents ELSE 0 END) pending
 FROM tracker_ledger e JOIN pub p ON p.redirect_slug=e.slug AND p.tracker_origin=e.origin
 JOIN tracker_events click ON click.origin=e.origin AND click.kind='click' AND click.tx_id=e.click_id AND click.slug=e.slug
 WHERE e.occurred_at>=?2 AND e.occurred_at<?3 AND click.occurred_at>=p.published_at GROUP BY p.variant_id
), direct AS (
 SELECT l.variant_id,sum(u.amount_micro) amount FROM usage_share u JOIN llm_usage l ON l.id=u.usage_id
 WHERE u.account_id=?1 AND l.at>=?2 AND l.at<?3 GROUP BY l.variant_id
), accepted AS (
 SELECT p.variant_id,min(p.redirect_slug IS NOT NULL AND p.tracker_origin!='') tracked FROM pub p JOIN variants v ON v.id=p.variant_id
 WHERE p.published_at>=?2 AND v.brand_id=?4 AND v.qc_status='PASSED' GROUP BY p.variant_id
)
SELECT coalesce(a.variant_id,''),coalesce(a.tracked,0),coalesce(c.sales,0),coalesce(c.refunds,0),coalesce(c.pending,0),coalesce(d.amount,0)
 FROM (SELECT variant_id FROM accepted UNION SELECT variant_id FROM cash) ids
 LEFT JOIN accepted a USING(variant_id) LEFT JOIN cash c USING(variant_id) LEFT JOIN direct d ON d.variant_id=a.variant_id ORDER BY ids.variant_id`

func (a *ProducerAccount) allocate(api int64, proxy, fixed *int64, missing bool) {
	a.Shared = api - a.Direct
	a.CostKnown = proxy != nil && fixed != nil && a.Unknown == 0 && !missing
	if proxy != nil {
		a.Shared += *proxy * 10000
	}
	if fixed != nil {
		a.Shared += *fixed * 10000
	}
	n := int64(len(a.Videos))
	for i := range a.Videos {
		v := &a.Videos[i]
		v.Shared = a.Shared / n
		if int64(i) < a.Shared%n {
			v.Shared++
		}
		if v.Tracked && a.CostKnown && a.Payout == 0 {
			profit := (v.Confirmed-v.Refunds)*10000 - v.Direct - v.Shared
			v.Profit = &profit
		}
	}
}

func (s *Store) ProducerMoney(ctx context.Context, brand, month, currency string, now time.Time) (ProducerEconomy, error) {
	var out ProducerEconomy
	if currency != "" && currency != "USD" {
		return out, errors.New("Облік ведеться в USD. Інші валюти не можна додавати без курсу й дати конвертації.")
	}
	if month == "" {
		month = now.UTC().Format("2006-01")
	}
	base, err := time.Parse("2006-01", month)
	if err != nil || base.Year() < 2020 || base.After(now) {
		return out, errors.New("Перевірте місяць звіту.")
	}
	start, end := monthBounds(base)
	out.Month = month
	tx, err := s.reader.BeginTx(ctx, nil)
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	g, err := readGoal(ctx, tx, brand, now)
	if err != nil {
		return out, err
	}
	out.BudgetCents = g.Goal.BudgetCents
	channels := map[string]GoalChannel{}
	for _, ch := range g.Channels {
		channels[ch.ID] = ch
	}
	err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM llm_usage l WHERE at>=?1 AND at<?2 AND
 (cost_micro IS NULL OR cost_micro!=coalesce((SELECT sum(amount_micro) FROM usage_share u WHERE u.usage_id=l.id AND u.account_id!=''),0)))
 OR EXISTS(SELECT 1 FROM tracker_events e LEFT JOIN publications p ON p.redirect_slug=e.slug AND p.tracker_origin=e.origin
 WHERE p.id IS NULL AND e.occurred_at>=?1 AND e.occurred_at<?2)`, start, end).Scan(&out.Unallocated)
	if err != nil {
		return out, err
	}
	rows, err := tx.QueryContext(ctx, channelReport, start, end, month, min(end, FormatTime(now.Add(-2*time.Hour))))
	if err != nil {
		return out, err
	}
	var accounts []ChannelPL
	for rows.Next() {
		var a ChannelPL
		if err = rows.Scan(&a.ID, &a.Platform, &a.Handle, &a.Posts, &a.Views, &a.CTA, &a.Tracked, &a.Clicks, &a.Conversions, &a.Pending, &a.Refunds, &a.CPA, &a.Payout, &a.Proxy, &a.Fixed, &a.API, &a.Unknown, &a.Stale); err != nil {
			rows.Close()
			return out, err
		}
		if _, ok := channels[a.ID]; ok {
			accounts = append(accounts, a)
		}
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return out, err
	}
	for _, ch := range accounts {
		a := ProducerAccount{ID: ch.ID, Channel: ch.Handle + " · " + ch.Platform, Payout: ch.Payout, Unknown: ch.Unknown, Restriction: channels[ch.ID].Reason}
		rows, err = tx.QueryContext(ctx, producerVideoSQL, ch.ID, start, end, brand)
		if err != nil {
			return out, err
		}
		for rows.Next() {
			var v ProducerVideo
			if err = rows.Scan(&v.ID, &v.Tracked, &v.Confirmed, &v.Refunds, &v.Pending, &v.Direct); err != nil {
				rows.Close()
				return out, err
			}
			a.Confirmed += v.Confirmed
			a.Refunds += v.Refunds
			a.Pending += v.Pending
			if v.ID != "" {
				a.Direct += v.Direct
				a.Videos = append(a.Videos, v)
			}
		}
		rows.Close()
		if err = rows.Err(); err != nil {
			return out, err
		}
		if a.Confirmed-a.Refunds != ch.CPA || a.Pending != ch.Pending || a.Direct > ch.API {
			return out, errors.New("Суми за роликами не збігаються з обліком каналу.")
		}
		a.allocate(ch.API, ch.Proxy, ch.Fixed, out.Unallocated || ch.Stale > 0)
		out.Accounts = append(out.Accounts, a)
	}
	return out, nil
}

func (out *ProducerEconomy) Compare(plan AllocationPlan) {
	for i := range out.Accounts {
		a := &out.Accounts[i]
		for _, ch := range plan.Channels {
			if a.ID != ch.AccountID {
				continue
			}
			a.Current = ch.DailyLimit
			a.Proposed = a.Current
			if ch.Guarded || ch.CampaignActive || ch.HealthStatus != "HEALTHY" || ch.AccountStatus != "ACTIVE" || !ch.BrandActive || ch.AllocationMode == "manual" || ch.LockDailyLimit > 0 {
				continue
			}
			for _, d := range plan.Decisions {
				if d.AccountID == a.ID && !d.OverriddenByManual {
					a.Proposed = d.NewLimit
					a.Restriction = d.Reason
				}
			}
		}
	}
}
