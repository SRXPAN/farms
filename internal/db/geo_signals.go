package db

import (
	"context"
	"fmt"
	"math"
	"time"
)

const AllocationWindowDays = 14

// Money is in millionths of a US dollar. Monthly bookings and proxy rates are
// apportioned over their calendar month, including when a window crosses New Year.
type AllocationSignals struct {
	Views             int64   `json:"views"`
	Views72           []int64 `json:"-"`
	TrackerMicro      int64   `json:"tracker_micro"`
	PlatformMicro     int64   `json:"platform_micro"`
	LLMMicro          int64   `json:"llm_micro"`
	ProxyMicro        int64   `json:"proxy_micro"`
	FixedMicro        int64   `json:"fixed_micro"` // monthly fixed costs of the channel (account_rates.fixed_cents)
	UnknownCosts      bool    `json:"unknown_costs"`
	TrackerIncomplete bool    `json:"tracker_incomplete"`
}

type AllocationChannel struct {
	ChannelAllocation
	AccountID     string            `json:"account_id"`
	BrandID       string            `json:"brand_id"`
	BrandActive   bool              `json:"brand_active"`
	Platform      string            `json:"platform"`
	Handle        string            `json:"handle"`
	AccountStatus string            `json:"account_status"`
	HealthStatus  string            `json:"health_status"`
	Published     int               `json:"published"`
	DailyLimit    int               `json:"max_posts_per_day"`
	FormatSec     int               `json:"format_sec"`
	LastChange    string            `json:"quota_changed_at"`
	Signals       AllocationSignals `json:"signals"`
	// Mission guard (0025): GeoROI may retune only own_product and growth channels without a
	// running client campaign. A guarded channel is treated like a manually locked one.
	Mission        string `json:"mission"`
	CampaignActive bool   `json:"campaign_active"`
	Guarded        bool   `json:"mission_guarded"`
}

// geoTunableSQL is the SQL form of !MissionGuarded for the platform_accounts row named t (the table
// name or its alias): the apply UPDATE and implicit replication re-check it.
func geoTunableSQL(t string) string {
	return t + `.mission IN ('own_product','growth') AND ` + t + `.account_status!='BANNED'
 AND NOT EXISTS(SELECT 1 FROM channel_campaigns gc WHERE gc.channel_id=` + t + `.id AND gc.active=1)`
}

// MissionGuarded reports that GeoROI must not change a channel's frequency or format: its mission
// is a client order or warmup, a client campaign rides on it, or it is banned.
func MissionGuarded(mission string, campaign bool, accountStatus string) bool {
	return (mission != MissionOwnProduct && mission != MissionGrowth) || campaign || accountStatus == "BANNED"
}

// Use the latest actual views of public posts, and the 72h cohort separately
// for the median. Never upgrade a later measurement to a historical sample.
const geoSignalsSQL = `WITH public AS (
 SELECT id,account_id,redirect_slug,tracker_origin,published_at FROM publications
 WHERE status='PUBLISHED' AND studio_visibility='public' AND published_at<=?2
), views AS (
 SELECT p.account_id,sum((SELECT pm.views FROM publication_metrics pm WHERE pm.publication_id=p.id
 AND pm.views IS NOT NULL AND pm.collected_at<=?2 ORDER BY pm.collected_at DESC,pm.id DESC LIMIT 1)) n
 FROM public p WHERE p.published_at>=?1 GROUP BY p.account_id
), cash AS (
 SELECT p.account_id,sum(e.recognized_cents)*10000 income
 FROM tracker_ledger e JOIN public p ON p.redirect_slug=e.slug AND p.tracker_origin=e.origin
 JOIN tracker_events click ON click.origin=e.origin AND click.kind='click' AND click.tx_id=e.click_id AND click.slug=e.slug
 WHERE e.kind IN ('conversion','refund') AND e.occurred_at>=?1 AND e.occurred_at<=?2 AND click.occurred_at>=p.published_at
 GROUP BY p.account_id
), costs AS (
 SELECT u.account_id,sum(u.amount_micro) api,sum(u.amount_micro IS NULL) missing FROM usage_share u
 JOIN llm_usage l ON l.id=u.usage_id WHERE l.at>=?1 AND l.at<=?2 GROUP BY u.account_id
), total AS (
 SELECT account_id,count(*) posts FROM publications WHERE status='PUBLISHED' AND published_at<=?2 GROUP BY account_id
), lag AS (
 SELECT DISTINCT p.account_id FROM public p LEFT JOIN tracker_cursor tc ON p.tracker_origin=tc.origin
 WHERE p.redirect_slug IS NOT NULL AND p.published_at>=?1 AND (tc.synced_at IS NULL OR tc.incomplete=1 OR tc.synced_at<?3 OR tc.synced_at<p.published_at)
)
SELECT a.id,a.brand_id,b.status='ACTIVE',a.platform,a.handle,a.account_status,a.health_status,a.max_posts_per_day,
 a.region_code,a.allocation_mode,coalesce(a.lock_daily_limit,0),coalesce(a.lock_format_sec,0),a.format_sec,
 coalesce(a.quota_changed_at,''),coalesce(t.posts,0),coalesce(v.n,0),coalesce(c.income,0),coalesce(u.api,0),
 coalesce(u.missing,0)>0,lag.account_id IS NOT NULL,a.mission,
 EXISTS(SELECT 1 FROM channel_campaigns cc WHERE cc.channel_id=a.id AND cc.active=1)
FROM platform_accounts a JOIN brands b ON a.brand_id=b.id JOIN region_policies r ON r.region_code=a.region_code
LEFT JOIN views v ON v.account_id=a.id LEFT JOIN cash c ON c.account_id=a.id LEFT JOIN costs u ON a.id=u.account_id
LEFT JOIN total t ON t.account_id=a.id LEFT JOIN lag ON lag.account_id=a.id
WHERE a.platform IN ('youtube','tiktok') ORDER BY r.rowid,a.platform,a.id`

func allocationSignals(ctx context.Context, q sqlQueryer, now time.Time) ([]AllocationChannel, error) {
	end := now.UTC()
	start := end.AddDate(0, 0, -AllocationWindowDays)
	rows, err := q.QueryContext(ctx, geoSignalsSQL, FormatTime(start), FormatTime(end), FormatTime(end.Add(-2*time.Hour)))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []AllocationChannel{}
	for rows.Next() {
		var a AllocationChannel
		m := &a.Signals
		if err := rows.Scan(&a.AccountID, &a.BrandID, &a.BrandActive, &a.Platform, &a.Handle, &a.AccountStatus, &a.HealthStatus, &a.DailyLimit,
			&a.RegionCode, &a.AllocationMode, &a.LockDailyLimit, &a.LockFormatSec, &a.FormatSec, &a.LastChange, &a.Published,
			&m.Views, &m.TrackerMicro, &m.LLMMicro, &m.UnknownCosts, &m.TrackerIncomplete, &a.Mission, &a.CampaignActive); err != nil {
			return nil, err
		}
		a.Guarded = MissionGuarded(a.Mission, a.CampaignActive, a.AccountStatus)
		list = append(list, a)
	}
	if err := rows.Err(); err != nil || len(list) == 0 {
		return list, err
	}
	byID := make(map[string]*AllocationSignals, len(list))
	for i := range list {
		byID[list[i].AccountID] = &list[i].Signals
	}
	if err := addCohorts(ctx, q, byID, start, end); err != nil {
		return nil, err
	}
	for from := start; from.Before(end); {
		first := time.Date(from.Year(), from.Month(), 1, 0, 0, 0, 0, time.UTC)
		next := first.AddDate(0, 1, 0)
		until := next
		if end.Before(next) {
			until = end
		}
		if err := addGeoBookings(ctx, q, byID, first.Format("2006-01"), until.Sub(from), next.Sub(first)); err != nil {
			return nil, fmt.Errorf("витрати регіону: %w", err)
		}
		from = until
	}
	return list, nil
}

func addCohorts(ctx context.Context, q sqlQueryer, index map[string]*AllocationSignals, start, end time.Time) error {
	rows, err := q.QueryContext(ctx, `SELECT p.account_id,m.views FROM cohort_samples c
 JOIN publications p ON p.id=c.publication_id JOIN publication_metrics m ON m.id=c.metric_id
 WHERE c.hours=72 AND p.status='PUBLISHED' AND p.studio_visibility='public'
 AND p.published_at>=?1 AND p.published_at<=?2 AND m.collected_at<=?2 AND m.views IS NOT NULL`, FormatTime(start), FormatTime(end))
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var views int64
		if err := rows.Scan(&id, &views); err != nil {
			return err
		}
		if m := index[id]; m != nil {
			m.Views72 = append(m.Views72, views)
		}
	}
	return rows.Err()
}

func addGeoBookings(ctx context.Context, q sqlQueryer, index map[string]*AllocationSignals, month string, overlap, total time.Duration) error {
	rows, err := q.QueryContext(ctx, `SELECT a.id,(a.proxy_env_key<>'' OR a.proxy_id IS NOT NULL),
 (SELECT sum(cents) FROM platform_revenue r WHERE r.account_id=a.id AND r.month=?1),
 (SELECT proxy_cents FROM account_rates r WHERE r.account_id=a.id AND r.month<=?1 ORDER BY month DESC LIMIT 1),
 (SELECT fixed_cents FROM account_rates r WHERE r.account_id=a.id AND r.month<=?1 ORDER BY month DESC LIMIT 1)
 FROM platform_accounts a WHERE region_code IS NOT NULL`, month)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var revenue, proxy, fixed *int64
		var usesProxy bool
		if err := rows.Scan(&id, &usesProxy, &revenue, &proxy, &fixed); err != nil {
			return err
		}
		m := index[id]
		if m == nil {
			continue
		}
		if proxy == nil && usesProxy {
			m.UnknownCosts = true
		}
		m.PlatformMicro += monthlyShare(revenue, overlap, total)
		m.ProxyMicro += monthlyShare(proxy, overlap, total)
		m.FixedMicro += monthlyShare(fixed, overlap, total)
	}
	return rows.Err()
}

func monthlyShare(cents *int64, overlap, total time.Duration) int64 {
	if cents == nil {
		return 0
	}
	return int64(math.Round(float64(*cents) * 10000 * float64(overlap) / float64(total)))
}
