package allocator

import (
	"strings"
	"time"

	"farms/internal/db"
)

type channel struct {
	decision                    *db.AllocationDecision
	low, high, target           int
	rank                        float64
	leader, replica             bool
	budgeted                    bool
	manual, recent, limitLocked bool
	reasons                     []string
}

func (c *channel) note(reason string) { c.reasons = append(c.reasons, reason) }

func calculate(plan *db.AllocationPlan) {
	now, _ := db.ParseTime(plan.AsOf)
	day := int(now.Unix() / int64(24*time.Hour/time.Second))
	cutoff := db.FormatTime(now.AddDate(0, 0, -7))
	pairs := scores(plan)
	policies := map[string]db.RegionPolicy{}
	for _, p := range plan.Regions {
		if pairs[market{p.RegionCode, "youtube"}] != nil {
			policies[p.RegionCode] = p
		}
	}
	plan.Decisions = make([]db.AllocationDecision, len(plan.Channels))
	work := make([]channel, len(plan.Channels))
	var pool, destinations, proven []*channel
	for i, a := range plan.Channels {
		p := policies[a.RegionCode]
		m := pairs[market{a.RegionCode, a.Platform}]
		d := &plan.Decisions[i]
		*d = db.AllocationDecision{
			Date: plan.AsOf, AccountID: a.AccountID, RegionCode: a.RegionCode, Platform: a.Platform,
			OldLimit: a.DailyLimit, NewLimit: a.DailyLimit, RecommendedLimit: a.DailyLimit,
			OldFormatSec: a.FormatSec, FormatSec: a.FormatSec, RecommendedFormatSec: a.FormatSec,
		}
		c := &work[i]
		c.decision = d
		c.limitLocked = a.LockDailyLimit > 0
		operator := plan.Mode == "manual" || p.Mode == "manual" || a.AllocationMode == "manual"
		// A channel whose mission GeoROI may not tune is held exactly like a manual one.
		c.manual = operator || a.Guarded
		d.OverriddenByManual = c.manual || a.LockDailyLimit > 0 || a.LockFormatSec > 0
		if !p.Enabled || m == nil || !active(a) {
			c.note("Регіон, бренд або канал неактивний")
			continue
		}
		d.ProfitScore = m.ProfitScore
		d.RecommendedFormatSec = p.Format(a.Platform)
		if !c.manual && a.LockFormatSec == 0 && !m.unknown && !m.lag {
			d.FormatSec = d.RecommendedFormatSec
		}
		if operator {
			c.note("Ручний режим")
		}
		if a.Guarded {
			c.note(guardNote(a))
		}
		if a.LockDailyLimit > 0 {
			c.note("Ліміт зафіксовано")
		}
		if a.LockFormatSec > 0 {
			c.note("Формат зафіксовано")
		}
		if a.HealthStatus != "HEALTHY" {
			c.note("Shield · " + a.HealthStatus)
		}
		if m.unknown || m.lag {
			if m.unknown {
				c.note("Невідомі витрати")
			}
			if m.lag {
				c.note("Неповні дані трекера")
			}
			continue
		}
		if a.AccountStatus == "WARMING_UP" {
			c.note("Прогрів каналу")
			continue
		}
		c.budgeted = a.HealthStatus == "HEALTHY" && !d.OverriddenByManual
		// Size recommendations as if unlocked. Only real auto destinations
		// receive usable clone slots at the end of the calculation.
		c.replica = a.HealthStatus == "HEALTHY" && accepts(p, policies)
		if c.budgeted && c.replica {
			destinations = append(destinations, c)
			if a.Published >= 15 {
				proven = append(proven, c)
			}
		}
		if a.Published < 15 {
			c.note("Менше 15 публікацій")
			continue
		}
		if d.ProfitScore == nil {
			c.note("Недостатньо переглядів або вимірів за 72 год")
			continue
		}
		c.recent = a.LastChange > cutoff
		c.low, c.high = max(1, p.MinDailyPosts), p.MaxDailyPosts
		c.rank = *d.ProfitScore * float64(p.ManualWeightPct) / 100
		if a.HealthStatus != "HEALTHY" {
			c.rank = min(c.rank, 0)
			c.high = min(c.high, d.OldLimit)
			c.low = min(c.low, c.high)
		}
		pool = append(pool, c)
	}
	// Compute advisory limits for all measured channels. A manually fixed
	// channel cannot donate its quota or take a place in the active ranking.
	recommend(pool, day)
	var unlocked []*channel
	for _, c := range pool {
		if !c.manual && !c.limitLocked {
			unlocked = append(unlocked, c)
		}
	}
	if len(unlocked) != len(pool) {
		recommend(unlocked, day)
	}
	total := 0
	for i, c := range work {
		d := c.decision
		if c.target > 0 {
			if c.leader {
				c.note("Пріоритет за прибутком")
			} else {
				c.note("Мінімальна активність")
			}
			if c.recent {
				c.note("Минуло менше 7 діб після зміни ліміту")
			} else if !c.manual && plan.Channels[i].LockDailyLimit == 0 {
				d.NewLimit = d.RecommendedLimit
			}
		}
		d.Reason = strings.Join(c.reasons, " · ")
		if c.budgeted {
			total += d.NewLimit
		}
	}
	correction := steer(plan, work, destinations, proven, split(total).replicas, day)
	plan.ShareReport = computeShareReport(plan, work)
	plan.ShareReport.Correction = &correction
}

// guardNote explains why GeoROI leaves a mission-guarded channel as it is.
func guardNote(a db.AllocationChannel) string {
	if a.CampaignActive {
		return "Кампанія клієнта: частоту й формат не змінюємо"
	}
	return "Місія «" + db.MissionLabel(a.Mission) + "»: частоту й формат не змінюємо"
}

func accepts(destination db.RegionPolicy, policies map[string]db.RegionPolicy) bool {
	for _, code := range destination.AutoReplicateFrom {
		if code != destination.RegionCode && policies[code].Enabled {
			return true
		}
	}
	return false
}
