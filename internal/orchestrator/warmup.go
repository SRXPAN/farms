package orchestrator

import (
	"strings"
	"time"
)

// WarmupPolicy describes the effective publishing allowance for an account based on its Ramp-Up stage.
// Never uses fake engagement; only throttles editorial volume (1/2 days -> 1/day -> target limit).
type WarmupPolicy struct {
	Allowed        bool
	MaxPerDay      int
	MinGapDays     int
	ShouldGraduate bool
}

// EffectiveWarmup computes the safe daily limit and inter-post day gap for an account.
func EffectiveWarmup(accountStatus string, warmupStartedAt *string, warmupDays, targetMax int, now time.Time) WarmupPolicy {
	if targetMax <= 0 {
		targetMax = 1
	}
	status := strings.ToUpper(strings.TrimSpace(accountStatus))
	if status == "ACTIVE" {
		return WarmupPolicy{Allowed: true, MaxPerDay: targetMax, MinGapDays: 1}
	}
	if status != "WARMING_UP" {
		return WarmupPolicy{Allowed: false}
	}
	if warmupDays <= 0 {
		return WarmupPolicy{Allowed: true, MaxPerDay: targetMax, MinGapDays: 1, ShouldGraduate: true}
	}
	var started time.Time
	if warmupStartedAt != nil && strings.TrimSpace(*warmupStartedAt) != "" {
		if parsed, err := time.Parse(time.RFC3339, strings.TrimSpace(*warmupStartedAt)); err == nil {
			started = parsed
		}
	}
	if started.IsZero() {
		// Newly entered WARMING_UP without timestamp starts at phase 1 (1 post / 2 days).
		return WarmupPolicy{Allowed: true, MaxPerDay: 1, MinGapDays: 2}
	}
	elapsedDays := int(now.UTC().Sub(started.UTC()) / (24 * time.Hour))
	if elapsedDays < 0 {
		elapsedDays = 0
	}
	if elapsedDays >= warmupDays {
		return WarmupPolicy{Allowed: true, MaxPerDay: targetMax, MinGapDays: 1, ShouldGraduate: true}
	}
	half := warmupDays / 2
	if half < 1 {
		half = 1
	}
	if elapsedDays < half {
		return WarmupPolicy{Allowed: true, MaxPerDay: 1, MinGapDays: 2}
	}
	return WarmupPolicy{Allowed: true, MaxPerDay: 1, MinGapDays: 1}
}
