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
