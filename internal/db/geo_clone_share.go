package db

import (
	"context"
	"fmt"
	"math"
	"time"
)

// CloneShareReport compares actual 14-day published output against the 70/20/10 GeoROI target.
type CloneShareReport struct {
	WindowDays        int     `json:"window_days"`
	Total             int     `json:"total"`
	Leaders           int     `json:"leaders"`
	Replicas          int     `json:"replicas"`
	Pulse             int     `json:"pulse"`
	LeadersPct        float64 `json:"leaders_pct"`
	ReplicasPct       float64 `json:"replicas_pct"`
	PulsePct          float64 `json:"pulse_pct"`
	TargetLeadersPct  int     `json:"target_leaders_pct"`
	TargetReplicasPct int     `json:"target_replicas_pct"`
	TargetPulsePct    int     `json:"target_pulse_pct"`
	DriftWarning      string  `json:"drift_warning,omitempty"`

	Correction *ShareCorrection `json:"correction,omitempty"`
}

// ShareMinPublications is the smallest window output whose clone share may steer the slots.
const ShareMinPublications = 10

// ShareCorrection says how the measured clone share changed today's implicit replication slots.
// Published and Replicas cover only the channels GeoROI steers itself, so they can be lower than
// the totals of the whole report.
type ShareCorrection struct {
	Published int  `json:"published"`
	Replicas  int  `json:"replicas"`
	Planned   int  `json:"planned"` // replicas that 20% of Published would give
	Required  int  `json:"required"`
	Enough    bool `json:"enough"`
	BaseSlots int  `json:"base_slots"`
	Slots     int  `json:"slots"`
}

// AccountShareCount holds raw published and replicated output per GeoROI channel.
type AccountShareCount struct {
	AccountID string
	Total     int
	Replicas  int
}

const cloneShareCountsSQL = `SELECT p.account_id,
 count(*) total,
 sum(CASE WHEN EXISTS(SELECT 1 FROM variant_replications vr WHERE vr.target_variant_id=p.variant_id)
  OR EXISTS(SELECT 1 FROM variants rv WHERE rv.id=p.variant_id AND rv.geo_source_publication IS NOT NULL)
  THEN 1 ELSE 0 END) replicas
FROM publications p
JOIN platform_accounts a ON a.id=p.account_id
WHERE p.status IN ('PUBLISHED','DRAFT_UPLOADED')
 AND coalesce(p.published_at, p.updated_at) >= ?1
 AND coalesce(p.published_at, p.updated_at) <= ?2
 AND a.region_code IS NOT NULL
 AND a.account_status IN ('ACTIVE','WARMING_UP')
GROUP BY p.account_id
ORDER BY p.account_id`

// PublishedShareCounts returns per-account published totals and replica counts in [now-windowDays, now].
func (s *Store) PublishedShareCounts(ctx context.Context, now time.Time, windowDays int) ([]AccountShareCount, error) {
	return publishedShareCounts(ctx, s.reader, now, windowDays)
}

func publishedShareCounts(ctx context.Context, q sqlQueryer, now time.Time, windowDays int) ([]AccountShareCount, error) {
	if windowDays <= 0 {
		windowDays = AllocationWindowDays
	}
	end := now.UTC()
	start := end.AddDate(0, 0, -windowDays)
	rows, err := q.QueryContext(ctx, cloneShareCountsSQL, FormatTime(start), FormatTime(end))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AccountShareCount{}
	for rows.Next() {
		var c AccountShareCount
		if err := rows.Scan(&c.AccountID, &c.Total, &c.Replicas); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func roundSharePct(part, total int) float64 {
	if total <= 0 {
		return 0
	}
	return math.Round(float64(part)*1000/float64(total)) / 10
}

// BuildCloneShareReport classifies published counts into leaders/replicas/pulse and flags drift.
func BuildCloneShareReport(windowDays int, counts []AccountShareCount, leaders map[string]bool) *CloneShareReport {
	if windowDays <= 0 {
		windowDays = AllocationWindowDays
	}
	r := &CloneShareReport{
		WindowDays:        windowDays,
		TargetLeadersPct:  70,
		TargetReplicasPct: 20,
		TargetPulsePct:    10,
	}
	for _, c := range counts {
		if c.Total <= 0 {
			continue
		}
		replicas := min(max(c.Replicas, 0), c.Total)
		organic := c.Total - replicas
		r.Replicas += replicas
		if leaders[c.AccountID] {
			r.Leaders += organic
		} else {
			r.Pulse += organic
		}
	}
	r.Total = r.Leaders + r.Replicas + r.Pulse
	if r.Total > 0 {
		r.LeadersPct = roundSharePct(r.Leaders, r.Total)
		r.ReplicasPct = roundSharePct(r.Replicas, r.Total)
		r.PulsePct = roundSharePct(r.Pulse, r.Total)
	}
	if r.Total >= ShareMinPublications && math.Abs(r.ReplicasPct-float64(r.TargetReplicasPct)) >= 10.0 {
		r.DriftWarning = fmt.Sprintf(
			"Відхилення частки реплік: факт %.1f%% (%d/%d) замість плану %d%% (лідери %.1f%%, пульс %.1f%%).",
			r.ReplicasPct, r.Replicas, r.Total, r.TargetReplicasPct, r.LeadersPct, r.PulsePct,
		)
	}
	return r
}
