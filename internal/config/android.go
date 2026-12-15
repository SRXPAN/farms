package config

import (
	"errors"
	"path/filepath"
	"strconv"
	"strings"
)

// Android holds Phase 6B physical device farm paths and hardware safety thresholds.
type Android struct {
	ADBPath       string
	ScrcpyPath    string
	MinBatteryPct int
	MaxTempC      float64
}

// Android parses and validates ADB_PATH, SCRCPY_PATH, ANDROID_MIN_BATTERY_PCT, and ANDROID_MAX_TEMP_C.
func (c Config) Android() (Android, error) {
	a := Android{
		MinBatteryPct: 15,
		MaxTempC:      43,
	}
	if v, ok := c.LookupSecret("ADB_PATH"); ok {
		a.ADBPath = filepath.Clean(v)
	}
	if v, ok := c.LookupSecret("SCRCPY_PATH"); ok {
		a.ScrcpyPath = filepath.Clean(v)
	}
	if raw, ok := c.LookupSecret("ANDROID_MIN_BATTERY_PCT"); ok {
		pct, err := strconv.Atoi(strings.TrimSpace(raw))
		if err != nil || pct < 1 || pct > 95 {
			return a, errors.New("ANDROID_MIN_BATTERY_PCT має бути в межах 1..95")
		}
		a.MinBatteryPct = pct
	}
	if raw, ok := c.LookupSecret("ANDROID_MAX_TEMP_C"); ok {
		temp, err := strconv.ParseFloat(strings.TrimSpace(raw), 64)
		if err != nil || temp < 25 || temp > 65 {
			return a, errors.New("ANDROID_MAX_TEMP_C має бути в межах 25..65")
		}
		a.MaxTempC = temp
	}
	return a, nil
}

func (c Config) redactedAndroid(m map[string]string) {
	a, _ := c.Android()
	if _, ok := c.Extras["ADB_PATH"]; ok || a.ADBPath != "" {
		m["ADB_PATH"] = a.ADBPath
	}
	if _, ok := c.Extras["SCRCPY_PATH"]; ok || a.ScrcpyPath != "" {
		m["SCRCPY_PATH"] = a.ScrcpyPath
	}
	m["ANDROID_MIN_BATTERY_PCT"] = strconv.Itoa(a.MinBatteryPct)
	m["ANDROID_MAX_TEMP_C"] = strconv.FormatFloat(a.MaxTempC, 'f', -1, 64)
}
