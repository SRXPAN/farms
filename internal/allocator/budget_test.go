package allocator

import (
	"testing"

	"farms/internal/db"
)

// With exactly 10 slots, a 5-slot ceiling and two profitable pairs, all
// three shares fit simultaneously without crossing the ±1 weekly guard.
func TestTenSlotsAcrossRegionsAndPlatforms(t *testing.T) {
	p := testPlan()
	p.AsOf = "2026-01-03T00:00:00.000Z"
	day, _ := db.ParseTime(p.AsOf)
	base := p.Channels[0]
	p.Channels = nil
	for i, code := range []string{"US", "UK", "DE"} {
		a := base
		a.AccountID = []string{"a", "b", "c"}[i]
		a.RegionCode = code
		a.Platform = []string{"youtube", "tiktok", "youtube"}[i]
		a.Signals.PlatformMicro = []int64{3_000_000, 1_000_000, -2_000_000}[i]
		a.DailyLimit = []int{5, 3, 2}[i]
		p.Regions[i].MaxDailyPosts = 5
		p.Channels = append(p.Channels, a)
	}
	p.AsOf = db.FormatTime(day.AddDate(0, 0, -int((day.Unix()/86400)%3)))
	calculate(&p)
	organic, clones, pulse := 0, 0, 0
	for i, d := range p.Decisions {
		if d.NewLimit != []int{5, 4, 1}[i] || d.FormatSec != []int{40, 70, 40}[i] {
			t.Fatal(p.Decisions)
		}
		clones += d.ReplicationSlots
		if i == 2 {
			pulse += d.NewLimit - d.ReplicationSlots
		} else {
			organic += d.NewLimit - d.ReplicationSlots
		}
	}
	if organic != 7 || clones != 2 || pulse != 1 {
		t.Fatal(organic, clones, pulse)
	}
	p.Regions[0].ManualWeightPct = 0
	p.Pairs = nil
	calculate(&p)
	if p.Decisions[0].NewLimit != 4 || p.Decisions[1].NewLimit != 4 {
		t.Fatal(p.Decisions)
	}
}

func TestManualLeaderDoesNotSpendAutomaticQuota(t *testing.T) {
	p := testPlan()
	leader := p.Channels[0]
	leader.AccountID = "manual"
	leader.RegionCode = "DE"
	leader.DailyLimit = 1
	leader.Signals.PlatformMicro = 20_000_000
	p.Regions[2].Mode = "manual"
	p.Channels = append(p.Channels, leader)
	calculate(&p)
	if p.Decisions[0].NewLimit != 3 || p.Decisions[1].NewLimit != 1 || p.Decisions[1].RecommendedLimit != 2 ||
		!p.Decisions[1].OverriddenByManual || p.Decisions[1].ReplicationSlots != 0 {
		t.Fatal(p.Decisions)
	}
}
