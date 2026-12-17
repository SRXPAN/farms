package config

import (
	"errors"
	"strconv"
	"time"
)

// Growth is opt-in. Invalid values never enable the background cycle.
type Growth struct {
	Enabled  bool
	Persist  bool
	Tick     time.Duration
	MinViews int
}

func (c Config) Growth() (Growth, error) {
	var g Growth
	raw, _ := c.LookupSecret("AUTOPILOT_ENABLED")
	if raw != "" && raw != "false" && raw != "true" {
		return g, errors.New("AUTOPILOT_ENABLED must be true or false")
	}
	g.Enabled = raw == "true"
	persistRaw, _ := c.LookupSecret("AUTOPILOT_PERSIST")
	if persistRaw != "" && persistRaw != "false" && persistRaw != "true" {
		return Growth{}, errors.New("AUTOPILOT_PERSIST must be true or false")
	}
	g.Persist = persistRaw != "false"
	interval := 300
	g.MinViews = 50
	for key, dst := range map[string]*int{"AUTOPILOT_TICK_SEC": &interval, "SHADOWBAN_MIN_VIEWS": &g.MinViews} {
		if val, ok := c.LookupSecret(key); ok {
			n, err := strconv.Atoi(val)
			if err != nil || n < 1 || n > 100000000 {
				return Growth{}, errors.New("invalid " + key)
			}
			*dst = n
		}
	}
	if interval < 30 || interval > 86400 {
		return Growth{}, errors.New("AUTOPILOT_TICK_SEC must be 30..86400")
	}
	g.Tick = time.Duration(interval) * time.Second
	return g, nil
}
