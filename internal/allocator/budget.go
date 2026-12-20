package allocator

import (
	"cmp"
	"slices"
)

type budget struct{ leaders, replicas, pulse int }

// Hamilton apportionment with an explicit tie order. No fractional posts
// survive rounding, including when the whole fleet has fewer than ten slots.
func split(n int) budget {
	parts := [3]int{7 * n, 2 * n, n}
	left := n - parts[0]/10 - parts[1]/10 - parts[2]/10
	order := []int{0, 1, 2}
	slices.SortStableFunc(order, func(a, b int) int { return parts[b]%10 - parts[a]%10 })
	for _, i := range order[:left] {
		parts[i] += 10
	}
	return budget{parts[0] / 10, parts[1] / 10, parts[2] / 10}
}

// Each slot is inside a destination's daily limit. Rotate the first destination
// by UTC date, keeping repeated previews and applies on that date identical.
func reserve(destinations []*channel, slots, day int) int {
	if len(destinations) == 0 {
		return slots
	}
	slices.SortFunc(destinations, byID)
	start := (day%len(destinations) + len(destinations)) % len(destinations)
	for slots > 0 {
		before := slots
		batch := max(1, slots/len(destinations))
		for i := range destinations {
			d := destinations[(start+i)%len(destinations)].decision
			n := min(slots, batch, d.NewLimit-d.ReplicationSlots)
			d.ReplicationSlots += n
			slots -= n
		}
		if before == slots {
			break
		}
	}
	return slots
}

func byID(a, b *channel) int { return cmp.Compare(a.decision.AccountID, b.decision.AccountID) }

func byRank(a, b *channel) int {
	if c := cmp.Compare(b.rank, a.rank); c != 0 {
		return c
	}
	return byID(a, b)
}

// The measured pool starts at the current limits. There is no separate supply
// of clone posts. Budget for at least one proven leader to reach its ceiling
// even on a single-channel installation. The weekly guard is applied later.
func recommend(pool []*channel, day int) {
	if len(pool) == 0 {
		return
	}
	slices.SortFunc(pool, byRank)
	var total, floor int
	var destinations []*channel
	for _, c := range pool {
		total += c.decision.OldLimit
		floor += c.low
		if c.replica {
			destinations = append(destinations, c)
		}
	}
	first := pool[0]
	if first.rank > 0 {
		total = max(total, floor+first.high-first.low)
	}
	b := split(total)
	// Use a provisional reservation to size organic quotas. Recompute the real
	// reservation from the limits that survive every safety and manual guard.
	b.leaders += reserve(destinations, b.replicas, day)
	var outsiders []*channel
	for _, c := range pool {
		d := c.decision
		c.leader = false
		goal := d.ReplicationSlots
		d.ReplicationSlots = 0
		if c.rank > 0 && b.leaders > 0 {
			n := min(b.leaders, max(0, c.high-goal))
			goal += n
			b.leaders -= n
			if c == first {
				goal = c.high
			}
			c.leader = true
		} else {
			outsiders = append(outsiders, c)
		}
		c.target = goal
	}
	// Equal pulse shares with the remainder going to higher-ranked outsiders.
	// This bucket sustains a channel but cannot raise a losing channel's quota.
	for i, c := range outsiders {
		n := b.pulse / len(outsiders)
		if i < b.pulse%len(outsiders) {
			n++
		}
		c.target = min(c.decision.OldLimit, c.target+n)
	}
	for _, c := range pool {
		c.target = max(c.low, min(c.high, c.target))
		old := c.decision.OldLimit
		c.decision.RecommendedLimit = max(old-1, min(old+1, c.target))
	}
}
