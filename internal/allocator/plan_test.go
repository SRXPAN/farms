package allocator

import (
	"fmt"
	"reflect"
	"testing"
	"time"

	"farms/internal/db"
)

var epoch = time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)

func testPlan() db.AllocationPlan {
	p := db.AllocationPlan{Mode: "auto", AsOf: db.FormatTime(epoch), WindowDays: 14}
	for _, code := range []string{"US", "UK", "DE", "FR"} {
		p.Regions = append(p.Regions, db.RegionPolicy{
			Enabled: true, Mode: "auto", RegionCode: code, ManualWeightPct: 25, MinDailyPosts: 1, MaxDailyPosts: 6,
			DefaultTikTokFormat: 70, DefaultShortsFormat: 40, AutoReplicateFrom: []string{"US", "DE"},
		})
	}
	p.Channels = []db.AllocationChannel{{
		ChannelAllocation: db.ChannelAllocation{AllocationMode: "auto", RegionCode: "US"},
		AccountID:         "a", BrandActive: true, AccountStatus: "ACTIVE", Platform: "tiktok", HealthStatus: "HEALTHY",
		Published: 15, DailyLimit: 2, FormatSec: 40,
		Signals: db.AllocationSignals{
			Views: 1000, Views72: []int64{105, 50}, TrackerMicro: 1_000_000, PlatformMicro: 700_000,
			ProxyMicro: 200_000, LLMMicro: 500_000,
		},
	}}
	return p
}

func TestScoreUsesPooledRPMAndRealCohorts(t *testing.T) {
	p := testPlan()
	b := p.Channels[0]
	b.AccountID = "b"
	b.Signals = db.AllocationSignals{Views: 3000, Views72: []int64{500, 101}, PlatformMicro: 1_000_000}
	p.Channels = append(p.Channels, b)
	calculate(&p)
	if len(p.Pairs) != 8 || len(p.Decisions) != 2 {
		t.Fatal(p)
	}
	m := p.Pairs[0]
	if *m.NetRPM != 0.5 || *m.Median72 != 103 || *m.ProfitScore != 51.5 || m.Shield != 1 {
		t.Fatal(m)
	}
	for _, other := range p.Pairs[1:] {
		if other.ProfitScore != nil || other.NetRPM != nil || other.Median72 != nil {
			t.Fatal(other)
		}
	}
	if p.Channels[0].Signals.Views72[0] != 105 || *p.Decisions[1].ProfitScore != 51.5 {
		t.Fatal("planner mutated the input cohort or did not use pooled profit")
	}
	for status, factor := range map[string]float64{"SHADOWBAN_SUSPECTED": 0.5, "COOLDOWN": 0.25} {
		for _, sign := range []int{1, -1} {
			p := testPlan()
			a := &p.Channels[0]
			a.HealthStatus = status
			if sign < 0 {
				a.Signals.LLMMicro += 2_000_000
			}
			calculate(&p)
			m, d := p.Pairs[0], p.Decisions[0]
			if m.Shield != factor || *m.ProfitScore != min(77.5*factor, 77.5*float64(sign)) ||
				d.ReplicationSlots != 0 || d.NewLimit > d.OldLimit {
				t.Fatal(status, sign, m, d)
			}
		}
	}
}

func TestManualLocksAndSafetyGuards(t *testing.T) {
	for _, tc := range []struct {
		name               string
		edit               func(*db.AllocationPlan, *db.AllocationChannel)
		limit, format, rec int
		manual             bool
	}{
		{"normal", func(*db.AllocationPlan, *db.AllocationChannel) {}, 3, 70, 3, false},
		{"global", func(p *db.AllocationPlan, _ *db.AllocationChannel) { p.Mode = "manual" }, 2, 40, 3, true},
		{"region", func(p *db.AllocationPlan, _ *db.AllocationChannel) { p.Regions[0].Mode = "manual" }, 2, 40, 3, true},
		{"channel", func(_ *db.AllocationPlan, a *db.AllocationChannel) { a.AllocationMode = "manual" }, 2, 40, 3, true},
		{"daily", func(_ *db.AllocationPlan, a *db.AllocationChannel) { a.LockDailyLimit = 2 }, 2, 70, 3, true},
		{"format", func(_ *db.AllocationPlan, a *db.AllocationChannel) { a.LockFormatSec = 40 }, 3, 40, 3, true},
		{"both", func(_ *db.AllocationPlan, a *db.AllocationChannel) { a.LockDailyLimit, a.LockFormatSec = 2, 40 }, 2, 40, 3, true},
		{"warming", func(_ *db.AllocationPlan, a *db.AllocationChannel) { a.AccountStatus = "WARMING_UP" }, 2, 70, 2, false},
		{"early", func(_ *db.AllocationPlan, a *db.AllocationChannel) { a.Published = 14 }, 2, 70, 2, false},
		{"recent", func(_ *db.AllocationPlan, a *db.AllocationChannel) {
			a.LastChange = db.FormatTime(epoch.Add(-7*24*time.Hour + time.Millisecond))
		}, 2, 70, 3, false},
		{"boundary", func(_ *db.AllocationPlan, a *db.AllocationChannel) {
			a.LastChange = db.FormatTime(epoch.Add(-7 * 24 * time.Hour))
		}, 3, 70, 3, false},
		{"brand", func(_ *db.AllocationPlan, a *db.AllocationChannel) { a.BrandActive = false }, 2, 40, 2, false},
		{"paused", func(p *db.AllocationPlan, _ *db.AllocationChannel) { p.Regions[0].Enabled = false }, 2, 40, 2, false},
		{"banned", func(_ *db.AllocationPlan, a *db.AllocationChannel) { a.AccountStatus = "BANNED" }, 2, 40, 2, false},
		{"planned", func(p *db.AllocationPlan, a *db.AllocationChannel) {
			p.Regions[0].RegionCode, a.RegionCode = "ES", "ES"
		}, 2, 40, 2, false},
		{"cost", func(_ *db.AllocationPlan, a *db.AllocationChannel) { a.Signals.UnknownCosts = true }, 2, 40, 2, false},
		{"lag", func(_ *db.AllocationPlan, a *db.AllocationChannel) { a.Signals.TrackerIncomplete = true }, 2, 40, 2, false},
		{"missing", func(_ *db.AllocationPlan, a *db.AllocationChannel) { a.Signals.Views72 = nil }, 2, 70, 2, false},
		{"zero views", func(_ *db.AllocationPlan, a *db.AllocationChannel) { a.Signals.Views = 0 }, 2, 70, 2, false},
		{"loss", func(_ *db.AllocationPlan, a *db.AllocationChannel) { a.Signals.LLMMicro += 2_000_000 }, 1, 70, 1, false},
		{"floor", func(p *db.AllocationPlan, a *db.AllocationChannel) {
			p.Regions[0].MinDailyPosts, a.Signals.LLMMicro = 2, 3_000_000
		}, 2, 70, 2, false},
		{"other default", func(p *db.AllocationPlan, a *db.AllocationChannel) {
			a.Platform, a.FormatSec = "youtube", 70
		}, 3, 40, 3, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := testPlan()
			tc.edit(&p, &p.Channels[0])
			calculate(&p)
			d := p.Decisions[0]
			if d.NewLimit != tc.limit || d.FormatSec != tc.format || d.RecommendedLimit != tc.rec ||
				d.OverriddenByManual != tc.manual || d.Date != p.AsOf || d.Reason == "" ||
				tc.manual && (d.ReplicationSlots != 0 || d.RecommendedFormatSec != 70) {
				t.Fatal(d)
			}
			switch tc.name {
			case "lag", "cost", "missing", "zero views":
				if d.ProfitScore != nil {
					t.Fatal("missing data produced an invented score")
				}
			}
		})
	}
}

func TestApportionmentAndRotation(t *testing.T) {
	for n := range 200 {
		b := split(n)
		if b.leaders+b.replicas+b.pulse != n || b.leaders < n*7/10 || b.replicas < n*2/10 || b.pulse < n/10 {
			t.Fatal(n, b)
		}
	}
	if split(10) != (budget{7, 2, 1}) || split(3) != (budget{2, 1, 0}) {
		t.Fatal("wrong proportions")
	}
	receivers := map[string]int{}
	for day := range 4 {
		p := testPlan()
		base := p.Channels[0]
		base.DailyLimit, base.Published = 1, 1
		p.Channels = nil
		p.AsOf = db.FormatTime(epoch.AddDate(0, 0, day))
		for i := range 4 {
			base.AccountID = fmt.Sprint(i)
			p.Channels = append(p.Channels, base)
		}
		copyPlan := p
		calculate(&p)
		calculate(&copyPlan)
		if !reflect.DeepEqual(p, copyPlan) {
			t.Fatal("unstable allocation")
		}
		count := 0
		for _, d := range p.Decisions {
			count += d.ReplicationSlots
			receivers[d.AccountID] += d.ReplicationSlots
			if d.ReplicationSlots > d.NewLimit {
				t.Fatal(d)
			}
		}
		if count != 1 {
			t.Fatal(p.Decisions)
		}
	}
	for id, n := range receivers {
		if n != 1 {
			t.Fatal(id, n)
		}
	}
}
