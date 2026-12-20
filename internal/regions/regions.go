// Package regions defines publishing markets independently of the languages available to TTS.
package regions

import "strings"

type Region struct {
	Code           string `json:"region_code"`
	Locale         string `json:"locale"`
	Timezone       string `json:"timezone"`
	Status         string `json:"status"`
	CreatorRewards bool   `json:"creator_rewards"`
	TikTokSec      int    `json:"default_tiktok_format"`
	ShortsSec      int    `json:"default_shorts_format"`
	LengthUnit     string `json:"length_unit"`
}

// Return a copy. Editing an allocation policy never alters the built-in catalog.
func All() []Region {
	return []Region{
		{"US", "en-US", "America/New_York", "active", true, 70, 40, "words"},
		{"UK", "en-GB", "Europe/London", "active", true, 70, 40, "words"},
		{"DE", "de-DE", "Europe/Berlin", "active", true, 70, 40, "words"},
		{"FR", "fr-FR", "Europe/Paris", "active", true, 70, 40, "words"},
		{"ES", "es-ES", "Europe/Madrid", "planned", false, 40, 40, "words"},
		{"PL", "pl-PL", "Europe/Warsaw", "planned", false, 40, 40, "words"},
		{"UA", "uk-UA", "Europe/Kyiv", "planned", false, 40, 40, "words"},
		{"JP", "ja-JP", "Asia/Tokyo", "planned", false, 40, 40, "chars"},
	}
}

func Lookup(code string) (Region, bool) {
	code = strings.ToUpper(strings.TrimSpace(code))
	if code == "GB" {
		code = "UK"
	}
	for _, r := range All() {
		if code == r.Code {
			return r, true
		}
	}
	return Region{}, false
}
