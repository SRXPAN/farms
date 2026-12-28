package config

import (
	"errors"
	"strconv"
	"time"
)

// Digest controls Telegram noise. In quiet mode only critical alerts are sent at once. The daily report comes at Hour of
// Zone; it goes together with quiet mode unless the owner turned it on or off on its own.
type Digest struct {
	Quiet   bool
	Enabled bool
	Hour    int
	Zone    string         // "" is the time of this computer
	Loc     *time.Location // nil is the time of this computer
}

// Now returns the clock of the owner.
func (d Digest) Now(now time.Time) time.Time {
	if d.Loc == nil {
		return now
	}
	return now.In(d.Loc)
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
	if zone := c.Value("TELEGRAM_DIGEST_TZ"); zone != "" {
		loc, err := time.LoadLocation(zone)
		if err != nil || zone == "Local" {
			return d, errors.New("TELEGRAM_DIGEST_TZ має бути назвою часового поясу, наприклад Europe/Kyiv")
		}
		d.Zone, d.Loc = zone, loc
	}
	d.Quiet = raw == "true"
	switch c.Value("TELEGRAM_DIGEST_ENABLED") {
	case "":
		d.Enabled = d.Quiet
	case "true":
		d.Enabled = true
	case "false":
	default:
		return d, errors.New("TELEGRAM_DIGEST_ENABLED має бути true або false")
	}
	return d, nil
}
