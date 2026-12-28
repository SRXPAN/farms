package config

import (
	"testing"
	"time"
)

func TestDigestSettings(t *testing.T) {
	for _, tc := range []struct {
		quiet, hour string
		want        Digest
		bad         bool
	}{
		{"", "", Digest{Hour: 21}, false},
		{"true", "0", Digest{Quiet: true, Enabled: true, Hour: 0}, false},
		{"false", "8", Digest{Hour: 8}, false},
		{"yes", "8", Digest{Hour: 21}, true},
		{"true", "24", Digest{Hour: 21}, true},
		{"true", "evening", Digest{Hour: 21}, true},
	} {
		c := Config{Extras: map[string]string{"TELEGRAM_QUIET_MODE": tc.quiet, "TELEGRAM_DIGEST_HOUR": tc.hour}}
		if got, err := c.Digest(); got != tc.want || (err != nil) != tc.bad {
			t.Errorf("%+v: %+v %v", tc, got, err)
		}
	}
}

func TestDigestHasItsOwnSwitchAndZone(t *testing.T) {
	at := time.Date(2026, 12, 28, 22, 30, 0, 0, time.UTC)
	for _, tc := range []struct {
		quiet, on, zone string
		enabled, bad    bool
		day             string
	}{
		{"false", "true", "Asia/Tokyo", true, false, "29 07:30"},
		{"true", "false", "America/New_York", false, false, "28 17:30"},
		{"true", "", "", true, false, "28 22:30"},
		{"true", "", "Mars/Base", false, true, ""},
		{"true", "", "Local", false, true, ""},
		{"true", "maybe", "", false, true, ""},
	} {
		d, err := Config{Extras: map[string]string{"TELEGRAM_QUIET_MODE": tc.quiet, "TELEGRAM_DIGEST_ENABLED": tc.on, "TELEGRAM_DIGEST_TZ": tc.zone}}.Digest()
		if (err != nil) != tc.bad || !tc.bad && (d.Enabled != tc.enabled || d.Now(at).Format("02 15:04") != tc.day) {
			t.Errorf("%+v: %+v %v", tc, d, err)
		}
	}
}
