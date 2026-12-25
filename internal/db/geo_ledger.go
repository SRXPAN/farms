package db

import (
	"context"
	"database/sql"
	"errors"
	"math"
	"time"
)

type AllocationDecision struct {
	Date                 string   `json:"date"`
	AccountID            string   `json:"account_id"`
	RegionCode           string   `json:"region_code"`
	Platform             string   `json:"platform"`
	ProfitScore          *float64 `json:"profit_score"`
	OldLimit             int      `json:"old_limit"`
	NewLimit             int      `json:"new_limit"`
	RecommendedLimit     int      `json:"recommended_limit"`
	OldFormatSec         int      `json:"old_format_sec"`
	FormatSec            int      `json:"format_sec"`
	RecommendedFormatSec int      `json:"recommended_format_sec"`
	ReplicationSlots     int      `json:"replication_slots"`
	Reason               string   `json:"reason"`
	OverriddenByManual   bool     `json:"overridden_by_manual"`
}

type AllocationPair struct {
	RegionCode  string   `json:"region_code"`
	Platform    string   `json:"platform"`
	ProfitScore *float64 `json:"profit_score"`
	NetRPM      *float64 `json:"net_rpm"`
	Median72    *float64 `json:"median_72h"`
	Shield      float64  `json:"shield"`
}

type AllocationPlan struct {
	Mode        string               `json:"mode"`
	AsOf        string               `json:"as_of"`
	WindowDays  int                  `json:"window_days"`
	Regions     []RegionPolicy       `json:"regions"`
	Channels    []AllocationChannel  `json:"channels"`
	Pairs       []AllocationPair     `json:"pairs"`
	Decisions   []AllocationDecision `json:"decisions"`
	ShareCounts []AccountShareCount  `json:"-"`
	ShareReport *CloneShareReport    `json:"share_report,omitempty"`
	Skipped     bool                 `json:"skipped"`
}

type AllocationOperation int

const (
	AllocationPreview AllocationOperation = iota
	AllocationApply
	AllocationDaily
)

const dailyKey = "allocator_last_utc_day"

func lastAllocationDay(ctx context.Context, q studioReader) (string, error) {
	var day string
	err := q.QueryRowContext(ctx, "SELECT coalesce((SELECT value FROM runtime_state WHERE key=?),'')", dailyKey).Scan(&day)
	return day, err
}

// PlanAllocation gives the planner a consistent snapshot. Preview only uses the query-only pool.
// Apply and daily recalculate under BEGIN IMMEDIATE so a preview can never overwrite a later lock.
// The callback is pure: it only populates Pairs and Decisions, without calling the Store.
func (s *Store) PlanAllocation(ctx context.Context, now time.Time, fallback string, op AllocationOperation, calculate func(*AllocationPlan)) (AllocationPlan, error) {
	day := now.UTC().Format(time.DateOnly)
	plan := AllocationPlan{AsOf: FormatTime(now), WindowDays: AllocationWindowDays, Decisions: []AllocationDecision{}, Pairs: []AllocationPair{}}
	read := func(q geoReader) error {
		var err error
		if plan.Mode, err = allocatorMode(ctx, q, fallback); err != nil {
			return err
		}
		if plan.Regions, err = regionPolicies(ctx, q); err != nil {
			return err
		}
		if plan.Channels, err = allocationSignals(ctx, q, now); err != nil {
			return err
		}
		if plan.ShareCounts, err = publishedShareCounts(ctx, q, now, plan.WindowDays); err != nil {
			return err
		}
		calculate(&plan)
		return nil
	}
	switch op {
	case AllocationPreview:
		tx, err := s.reader.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
		if err != nil {
			return plan, err
		}
		defer tx.Rollback()
		err = read(tx)
		return plan, err
	case AllocationDaily:
		last, err := lastAllocationDay(ctx, s.reader)
		if err != nil {
			return plan, err
		}
		if last >= day {
			plan.Skipped = true
			return plan, nil
		}
	case AllocationApply:
	default:
		return plan, errors.New("невідома дія розподілу")
	}
	err := s.WithWriteTx(ctx, func(c *sql.Conn) error {
		if op == AllocationDaily {
			last, err := lastAllocationDay(ctx, c)
			if err != nil {
				return err
			}
			if last >= day {
				plan.Skipped = true
				return nil
			}
		}
		if err := read(c); err != nil {
			return err
		}
		if err := writeAllocation(ctx, c, &plan, now); err != nil {
			return err
		}
		_, err := c.ExecContext(ctx, `INSERT INTO runtime_state(key,value,updated_at) VALUES(?,?,?)
 ON CONFLICT(key) DO UPDATE SET value=excluded.value,updated_at=excluded.updated_at WHERE runtime_state.value<excluded.value`,
			dailyKey, day, plan.AsOf)
		return err
	})
	return plan, err
}

const decisionColumns = `date,account_id,region_code,platform,profit_score,old_limit,new_limit,recommended_limit,
 old_format_sec,format_sec,recommended_format_sec,replication_slots,reason,overridden_by_manual`

func writeAllocation(ctx context.Context, c *sql.Conn, plan *AllocationPlan, now time.Time) error {
	policies := map[string]RegionPolicy{}
	for _, r := range plan.Regions {
		policies[r.RegionCode] = r
	}
	channels := map[string]AllocationChannel{}
	for _, a := range plan.Channels {
		channels[a.AccountID] = a
	}
	for i := range plan.Decisions {
		d := &plan.Decisions[i]
		a, ok := channels[d.AccountID]
		if !ok || d.RegionCode != a.RegionCode || d.Platform != a.Platform || d.OldLimit != a.DailyLimit || d.OldFormatSec != a.FormatSec || d.Reason == "" {
			return errors.New("рішення не відповідає каналу")
		}
		delete(channels, d.AccountID)
		r := policies[a.RegionCode]
		manual := plan.Mode == "manual" || r.Mode == "manual" || a.AllocationMode == "manual" || a.Guarded
		frozen := manual || !r.Enabled || !a.BrandActive || a.AccountStatus != "ACTIVE" && a.AccountStatus != "WARMING_UP"
		if d.ProfitScore != nil && (math.IsNaN(*d.ProfitScore) || math.IsInf(*d.ProfitScore, 0)) ||
			(frozen || a.LockFormatSec > 0) && d.FormatSec != a.FormatSec ||
			(frozen || a.LockDailyLimit > 0 || a.AccountStatus == "WARMING_UP" || a.Published < 15 || a.LastChange > FormatTime(now.AddDate(0, 0, -7))) && d.NewLimit != a.DailyLimit ||
			(frozen || a.AccountStatus != "ACTIVE" || a.LockDailyLimit > 0 || a.LockFormatSec > 0 || a.HealthStatus != "HEALTHY") && d.ReplicationSlots != 0 ||
			d.NewLimit < 1 || d.NewLimit > a.DailyLimit+1 || d.NewLimit < a.DailyLimit-1 {
			return errors.New("порушено захист квоти або формату")
		}
		d.Date = plan.AsOf
		d.OverriddenByManual = manual || a.LockDailyLimit > 0 || a.LockFormatSec > 0
		if a.DailyLimit != d.NewLimit || a.FormatSec != d.FormatSec {
			// GeoROI writes only frequency and format, never the passport (proxy, region, brand), and
			// only on a channel whose mission it may tune. A guarded row keeps its values.
			if err := applyTunable(ctx, c, d, a); err != nil {
				return err
			}
		}
		if _, err := c.ExecContext(ctx, "INSERT INTO allocator_runs("+decisionColumns+") VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?)",
			d.Date, d.AccountID, d.RegionCode, d.Platform, d.ProfitScore, d.OldLimit, d.NewLimit, d.RecommendedLimit,
			d.OldFormatSec, d.FormatSec, d.RecommendedFormatSec, d.ReplicationSlots, d.Reason, d.OverriddenByManual); err != nil {
			return err
		}
	}
	if len(channels) != 0 {
		return errors.New("план не охоплює всі канали")
	}
	return nil
}

// applyTunable writes one decision's limit and format. If the mission guard refuses the row in SQL
// (the snapshot said it was tunable), the decision is recorded unchanged instead of failing the run.
func applyTunable(ctx context.Context, c *sql.Conn, d *AllocationDecision, a AllocationChannel) error {
	res, err := c.ExecContext(ctx, `UPDATE platform_accounts SET max_posts_per_day=?,format_sec=?,updated_at=?
 WHERE id=? AND `+geoTunableSQL("platform_accounts"), d.NewLimit, d.FormatSec, d.Date, d.AccountID)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n > 0 {
		return err
	}
	var exists bool
	if err := c.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM platform_accounts WHERE id=?)`, d.AccountID).Scan(&exists); err != nil {
		return err
	}
	if !exists {
		return errors.New("канал не знайдено")
	}
	d.NewLimit, d.FormatSec, d.ReplicationSlots, d.OverriddenByManual = a.DailyLimit, a.FormatSec, 0, true
	d.Reason += " · Місія каналу: GeoROI не змінює канал"
	return nil
}

func (s *Store) AllocatorHistory(ctx context.Context, limit int) ([]AllocationDecision, error) {
	rows, err := s.reader.QueryContext(ctx, "SELECT "+decisionColumns+" FROM allocator_runs ORDER BY date DESC,id DESC LIMIT ?", clampLimit(limit))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []AllocationDecision{}
	for rows.Next() {
		var d AllocationDecision
		err = rows.Scan(&d.Date, &d.AccountID, &d.RegionCode, &d.Platform, &d.ProfitScore, &d.OldLimit, &d.NewLimit, &d.RecommendedLimit,
			&d.OldFormatSec, &d.FormatSec, &d.RecommendedFormatSec, &d.ReplicationSlots, &d.Reason, &d.OverriddenByManual)
		if err != nil {
			return nil, err
		}
		list = append(list, d)
	}
	return list, rows.Err()
}
