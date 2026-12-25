package allocator

import (
	"slices"

	"farms/internal/db"
	"farms/internal/regions"
)

type market struct{ region, platform string }

type sample struct {
	db.AllocationPair
	views, netMicro float64
	cohort          []int64
	unknown, lag    bool
}

func active(a db.AllocationChannel) bool {
	return a.BrandActive && (a.AccountStatus == "ACTIVE" || a.AccountStatus == "WARMING_UP")
}

func (m *sample) include(a db.AllocationChannel) {
	s := a.Signals
	m.views += float64(s.Views)
	m.netMicro += float64(s.TrackerMicro) + float64(s.PlatformMicro) - float64(s.LLMMicro) - float64(s.ProxyMicro) - float64(s.FixedMicro)
	m.unknown = m.unknown || s.UnknownCosts
	m.lag = m.lag || s.TrackerIncomplete
	m.cohort = append(m.cohort, s.Views72...)
	// The strongest current warning in this market wins.
	switch a.HealthStatus {
	case "COOLDOWN":
		m.Shield = min(m.Shield, 0.25)
	case "SHADOWBAN_SUSPECTED":
		m.Shield = min(m.Shield, 0.5)
	}
}

func (m *sample) score() {
	if n := len(m.cohort); n > 0 {
		slices.Sort(m.cohort)
		median := (float64(m.cohort[(n-1)/2]) + float64(m.cohort[n/2])) / 2
		m.Median72 = &median
	}
	if m.views <= 0 || m.unknown || m.lag {
		return
	}
	// Micro-USD / 1e6 * 1000 / views = net dollars per 1000 views.
	rpm := m.netMicro / 1000 / m.views
	m.NetRPM = &rpm
	if m.Median72 != nil {
		// ProfitScore = net RPM × median 72h views × Shield. A warning
		// must never make a loss look smaller than an unpenalized loss.
		profit := rpm * *m.Median72
		if profit > 0 {
			profit *= m.Shield
		}
		m.ProfitScore = &profit
	}
}

func scores(plan *db.AllocationPlan) map[market]*sample {
	index := map[market]*sample{}
	var order []*sample
	for _, r := range regions.All() {
		if r.Status != "active" {
			continue
		}
		for _, platform := range []string{"tiktok", "youtube"} {
			m := &sample{AllocationPair: db.AllocationPair{RegionCode: r.Code, Platform: platform, Shield: 1}}
			index[market{r.Code, platform}] = m
			order = append(order, m)
		}
	}
	for _, a := range plan.Channels {
		if m := index[market{a.RegionCode, a.Platform}]; m != nil && active(a) {
			m.include(a)
		}
	}
	for _, m := range order {
		m.score()
		plan.Pairs = append(plan.Pairs, m.AllocationPair)
	}
	return index
}
