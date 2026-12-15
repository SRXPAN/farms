package config

import "testing"

func TestDigestSettings(t *testing.T) {
	for _, tc := range []struct {
		quiet, hour string
		want        Digest
		bad         bool
	}{
		{"", "", Digest{false, 21}, false},
		{"true", "0", Digest{true, 0}, false},
		{"false", "8", Digest{false, 8}, false},
		{"yes", "8", Digest{false, 21}, true},
		{"true", "24", Digest{false, 21}, true},
		{"true", "evening", Digest{false, 21}, true},
	} {
		c := Config{Extras: map[string]string{"TELEGRAM_QUIET_MODE": tc.quiet, "TELEGRAM_DIGEST_HOUR": tc.hour}}
		if got, err := c.Digest(); got != tc.want || (err != nil) != tc.bad {
			t.Errorf("%+v: %+v %v", tc, got, err)
		}
	}
}
