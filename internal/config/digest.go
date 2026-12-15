package config

import (
	"errors"
	"strconv"
)

// Digest controls Telegram noise. In quiet mode only critical alerts are sent at once, the rest
// is summed up in one report per day at Hour (local time).
type Digest struct {
	Quiet bool
	Hour  int
}

// Digest returns the defaults together with an error when a value is invalid.
func (c Config) Digest() (Digest, error) {
	d := Digest{Hour: 21}
	raw, _ := c.LookupSecret("TELEGRAM_QUIET_MODE")
	if raw != "" && raw != "false" && raw != "true" {
		return d, errors.New("TELEGRAM_QUIET_MODE має бути true або false")
	}
	if val, ok := c.LookupSecret("TELEGRAM_DIGEST_HOUR"); ok {
		hour, err := strconv.Atoi(val)
		if err != nil || hour < 0 || hour > 23 {
			return d, errors.New("TELEGRAM_DIGEST_HOUR має бути в межах 0..23")
		}
		d.Hour = hour
	}
	d.Quiet = raw == "true"
	return d, nil
}
