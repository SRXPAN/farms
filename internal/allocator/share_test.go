package allocator

import (
	"context"
	"reflect"
	"testing"

	"farms/internal/db"
)

// sharePlan has four healthy channels of five posts a day: 20 slots, 4 of them clones by plan.
func sharePlan(published, replicas int) db.AllocationPlan {
	p := testPlan()
	base := p.Channels[0]
	base.DailyLimit, base.Published = 5, 100
	base.LastChange = p.AsOf // keeps the limits still, only the slots move
	p.Channels = nil
	for _, id := range []string{"a", "b", "c", "d"} {
		base.AccountID = id
		p.Channels = append(p.Channels, base)
	}
	p.ShareCounts = []db.AccountShareCount{{AccountID: "a", Total: published, Replicas: replicas}}
	return p
}

func slotsOf(p db.AllocationPlan) (n int) {
	for _, d := range p.Decisions {
		n += d.ReplicationSlots
	}
	return n
}

func TestShareCorrectsReplicationSlots(t *testing.T) {
	for _, tc := range []struct {
		name                string
		published, replicas int
		want                int
	}{
		{"on plan", 280, 56, 4},
		{"deficit", 280, 28, 6},       // 28 missing over 14 days = +2
		{"empty share", 280, 0, 8},    // 56 missing = +4, exactly double
		{"bounded", 2800, 0, 8},       // +40 asked, the base may only double
		{"surplus", 280, 84, 2},       // 28 too many = -2
		{"huge surplus", 280, 280, 0}, // never below zero
		{"too little data", 9, 0, 4},
		{"no data", 0, 0, 4},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := sharePlan(tc.published, tc.replicas)
			calculate(&p)
			c := p.ShareReport.Correction
			if got := slotsOf(p); got != tc.want || c.Slots != got || c.BaseSlots != 4 ||
				c.Published != tc.published || c.Replicas != tc.replicas || c.Enough != (tc.published >= 10) {
				t.Fatalf("slots %d, want %d: %+v", got, tc.want, c)
			}
			for _, d := range p.Decisions {
				if d.NewLimit != 5 || d.ReplicationSlots > d.NewLimit {
					t.Fatal(d)
				}
			}
			again := sharePlan(tc.published, tc.replicas)
			calculate(&again)
			if !reflect.DeepEqual(p, again) {
				t.Fatal("same snapshot, different plan")
			}
		})
	}
}

// A small gap is not rounded away or repeated daily: the window receives exactly its missing posts.
func TestPortionSpreadsWholeGap(t *testing.T) {
	for _, gap := range []int{0, 1, 3, 14, 29, -3, -29} {
		for _, start := range []int{0, 5, 20806} {
			sum := 0
			for d := range 14 {
				sum += portion(gap, 14, start+d)
			}
			if sum != gap {
				t.Fatal(gap, start, sum)
			}
		}
	}
}

func TestShareCorrectionRespectsGuards(t *testing.T) {
	// Only "b" may take extra slots: the others are paused, client-bound, locked or too young.
	p := sharePlan(280, 0)
	p.ShareCounts[0].AccountID = "b"
	p.Channels[0].Guarded, p.Channels[0].CampaignActive = true, true
	p.Channels[2].AccountStatus = "WARMING_UP"
	p.Channels[3].LockDailyLimit = 5
	young := p.Channels[1]
	young.AccountID, young.Published, young.DailyLimit = "e", 14, 5
	banned := p.Channels[1]
	banned.AccountID, banned.AccountStatus = "f", "BANNED"
	p.Channels = append(p.Channels, young, banned)
	// Output of a client channel is not part of the measured share.
	p.ShareCounts = append(p.ShareCounts, db.AccountShareCount{AccountID: "a", Total: 500})
	calculate(&p)
	c := p.ShareReport.Correction
	if c.Published != 280 || c.BaseSlots != 2 || c.Slots != 4 || slotsOf(p) != 4 {
		t.Fatalf("%+v", c)
	}
	for _, d := range p.Decisions {
		switch d.AccountID {
		case "b":
			if d.ReplicationSlots < 3 || d.ReplicationSlots > d.NewLimit {
				t.Fatal(d)
			}
		case "e":
			if d.ReplicationSlots > 1 {
				t.Fatal("extra slots on a channel below 15 publications", d)
			}
		default:
			if d.ReplicationSlots != 0 {
				t.Fatal("guarded channel got clones", d)
			}
		}
	}

	// The daily limit wins over the correction.
	p = sharePlan(280, 0)
	p.Channels = p.Channels[:1]
	p.Channels[0].DailyLimit = 1
	calculate(&p)
	if got := slotsOf(p); got > 1 || p.ShareReport.Correction.Slots != got {
		t.Fatal(p.Decisions, p.ShareReport.Correction)
	}

	p = sharePlan(280, 0)
	p.Mode = "manual"
	calculate(&p)
	if slotsOf(p) != 0 || p.ShareReport.Correction.Slots != 0 {
		t.Fatal("manual mode corrected", p.Decisions)
	}
}

// Apply stores the corrected slots, passes the ledger's own guards and gives the same answer when
// repeated on the same day.
func TestApplyStoresCorrectedSlots(t *testing.T) {
	svc, a := fixture(t)
	ctx := context.Background()
	seedRevenue(t, svc.Store, a)
	first, err := svc.Apply(ctx)
	check(t, err)
	second, err := svc.Preview(ctx)
	check(t, err)
	c := first.ShareReport.Correction
	if c == nil || !c.Enough || c.Published != 15 || c.Replicas != 0 || c.Planned != 3 || c.Slots != slotsOf(first) {
		t.Fatalf("%+v", c)
	}
	var stored int
	check(t, svc.Store.Reader().QueryRow(`SELECT sum(replication_slots) FROM allocator_runs`).Scan(&stored))
	if stored != c.Slots || second.ShareReport.Correction.Slots != c.Slots {
		t.Fatal(stored, c, second.ShareReport.Correction)
	}
}
