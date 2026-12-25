package allocator

import (
	"testing"

	"farms/internal/db"
)

// Fixed monthly costs of a channel (account_rates.fixed_cents) are part of its net result,
// like proxy, LLM and platform money.
func TestNetIncludesFixedCosts(t *testing.T) {
	a := db.AllocationChannel{Signals: db.AllocationSignals{Views: 1000, TrackerMicro: 900, ProxyMicro: 100}}
	var without, with sample
	without.include(a)
	a.Signals.FixedMicro = 300
	with.include(a)
	if without.netMicro != 800 || with.netMicro != 500 {
		t.Fatalf("net must subtract fixed costs: without=%v with=%v", without.netMicro, with.netMicro)
	}
}
