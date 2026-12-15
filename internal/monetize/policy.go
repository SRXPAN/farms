// Package monetize holds the pure rules of paid and organic videos: duration presets,
// CTA rotation and UTM links. It knows nothing about storage or rendering.
package monetize

import (
	"errors"
	"slices"
)

// Setting values stored for brands and topics.
const (
	Short40   = "short_40s"
	Rewards70 = "rewards_70s"

	CTAAlways = "always"
	CTARatio  = "ratio_80_20"
	CTAOff    = "off"

	ApproveManual = "manual"
	ApproveQC     = "qc_pass"
)

// Policy is the monetization setup of a brand, or the overrides of a topic (empty = inherit).
type Policy struct {
	Preset  string `json:"target_duration_preset"`
	CTA     string `json:"cta_rotation_mode"`
	Approve string `json:"auto_approve_policy"`
}

// Validate accepts empty values only for topic overrides.
func (p Policy) Validate(inherit bool) error {
	ok := func(v string, allowed ...string) bool { return v == "" && inherit || slices.Contains(allowed, v) }
	if !ok(p.Preset, Short40, Rewards70) || !ok(p.CTA, CTAAlways, CTARatio, CTAOff) || !ok(p.Approve, ApproveManual, ApproveQC) {
		return errors.New("перевірте тривалість, режим CTA та схвалення")
	}
	return nil
}

// Preset bounds one video length from the script to the finished file.
type Preset struct {
	ID        string
	TargetSec int
	// Budget requested from the LLM and the wider range accepted from it.
	MinWords, MaxWords             int
	AcceptMinWords, AcceptMaxWords int
	MinScenes, MaxScenes           int
	AcceptMinScenes                int
	AcceptMaxScenes                int
	MinShots                       int // distinct clean shots needed before writing a script
	// Narration range. It is narrower than the QC range of the finished file.
	MinVoiceSec, MaxVoiceSec float64
	MinVideoSec, MaxVideoSec float64
}

var presets = map[string]Preset{
	Short40: {
		ID: Short40, TargetSec: 40, MinWords: 95, MaxWords: 125, AcceptMinWords: 80, AcceptMaxWords: 135,
		MinScenes: 6, MaxScenes: 9, AcceptMinScenes: 4, AcceptMaxScenes: 12, MinShots: 6,
		MinVoiceSec: 20.5, MaxVoiceSec: 57, MinVideoSec: 20, MaxVideoSec: 58,
	},
	// TikTok Creator Rewards pays only for videos longer than a minute. The upper bound is a
	// sanity cap that still fits YouTube Shorts.
	Rewards70: {
		ID: Rewards70, TargetSec: 71, MinWords: 175, MaxWords: 215, AcceptMinWords: 175, AcceptMaxWords: 225,
		MinScenes: 12, MaxScenes: 16, AcceptMinScenes: 11, AcceptMaxScenes: 18, MinShots: 12,
		MinVoiceSec: 62, MaxVoiceSec: 119, MinVideoSec: 61, MaxVideoSec: 120,
	},
}

// PresetFor returns the limits of a preset. Unknown values fall back to the default length.
func PresetFor(id string) Preset {
	if p, ok := presets[id]; ok {
		return p
	}
	return presets[Short40]
}

// ctaEvery is the length of one 80/20 cycle: four organic videos, then one with the CTA.
const ctaEvery = 5

// CarriesCTA decides whether the video taking rotation slot (0-based) sells.
func CarriesCTA(mode string, slot int) bool {
	switch mode {
	case CTAAlways:
		return true
	case CTARatio:
		return slot%ctaEvery == ctaEvery-1
	}
	return false
}
