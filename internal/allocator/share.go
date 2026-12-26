package allocator

import "farms/internal/db"

// computeShareReport classifies published GeoROI output using the leader flags decided by calculate.
func computeShareReport(plan *db.AllocationPlan, work []channel) *db.CloneShareReport {
	leaders := make(map[string]bool, len(work))
	for _, c := range work {
		if c.leader && c.decision != nil {
			leaders[c.decision.AccountID] = true
		}
	}
	return db.BuildCloneShareReport(plan.WindowDays, plan.ShareCounts, leaders)
}

// steer places today's clone slots and corrects them by the measured clone share. The gap between
// 20% of the window's output and its real replicas is spread evenly over the window, one whole slot
// at a time, so one plan date always gets one answer and the correction fades as the gap closes.
// It at most doubles the base slots (or adds a single one), stays inside each channel's limit and
// gives extra slots only to channels past the 15-publication rule. A surplus only takes implicit
// slots away: explicit brand rules do not spend them.
func steer(plan *db.AllocationPlan, work []channel, destinations, proven []*channel, base, day int) db.ShareCorrection {
	s := db.ShareCorrection{Required: db.ShareMinPublications}
	steered := make(map[string]bool, len(work))
	for _, c := range work {
		steered[c.decision.AccountID] = c.budgeted
	}
	for _, n := range plan.ShareCounts {
		if steered[n.AccountID] {
			s.Published += n.Total
			s.Replicas += n.Replicas
		}
	}
	s.Planned = (s.Published + 2) / 5
	s.Enough = s.Published >= s.Required
	s.BaseSlots = base - reserve(destinations, base, day)
	s.Slots = s.BaseSlots
	if !s.Enough || len(destinations) == 0 {
		return s
	}
	bound := max(1, s.BaseSlots)
	step := max(-bound, min(bound, portion(s.Planned-s.Replicas, plan.WindowDays, day)))
	switch {
	case step > 0:
		s.Slots += step - reserve(proven, step, day)
	case step < 0:
		for _, c := range destinations {
			c.decision.ReplicationSlots = 0
		}
		s.Slots = max(0, s.BaseSlots+step)
		reserve(destinations, s.Slots, day)
	}
	return s
}

// portion is this day's whole share of gap posts spread over window days. Any window consecutive
// days with the same gap add up to exactly that gap.
func portion(gap, window, day int) int {
	if gap < 0 {
		return -portion(-gap, window, day)
	}
	if window <= 0 {
		return 0
	}
	i := (day%window + window) % window
	return (i+1)*gap/window - i*gap/window
}
