package config

import (
	"strings"
	"testing"
	"time"
)

func TestGrowthConfig(t *testing.T) {
	defaults, err := (Config{}).Growth()
	if err != nil {
		t.Fatalf("defaults err=%v", err)
	}
	if defaults.Enabled || !defaults.Persist || defaults.Tick != 300*time.Second || defaults.MinViews != 50 {
		t.Fatalf("unexpected defaults: %+v", defaults)
	}

	for _, tc := range []struct {
		name    string
		env     map[string]string
		want    Growth
		wantErr string
	}{
		{
			name: "persist false and enabled true",
			env: map[string]string{
				"AUTOPILOT_ENABLED":  "true",
				"AUTOPILOT_PERSIST":  "false",
				"AUTOPILOT_TICK_SEC": "60",
			},
			want: Growth{Enabled: true, Persist: false, Tick: 60 * time.Second, MinViews: 50},
		},
		{
			name: "persist true explicit",
			env: map[string]string{
				"AUTOPILOT_PERSIST": "true",
			},
			want: Growth{Enabled: false, Persist: true, Tick: 300 * time.Second, MinViews: 50},
		},
		{
			name:    "invalid persist",
			env:     map[string]string{"AUTOPILOT_PERSIST": "maybe"},
			wantErr: "AUTOPILOT_PERSIST must be true or false",
		},
		{
			name:    "invalid enabled",
			env:     map[string]string{"AUTOPILOT_ENABLED": "yes"},
			wantErr: "AUTOPILOT_ENABLED must be true or false",
		},
		{
			name:    "tick below minimum",
			env:     map[string]string{"AUTOPILOT_TICK_SEC": "29"},
			wantErr: "AUTOPILOT_TICK_SEC must be 30..86400",
		},
		{
			name:    "tick above maximum",
			env:     map[string]string{"AUTOPILOT_TICK_SEC": "86401"},
			wantErr: "AUTOPILOT_TICK_SEC must be 30..86400",
		},
		{
			name:    "tick non numeric",
			env:     map[string]string{"AUTOPILOT_TICK_SEC": "abc"},
			wantErr: "invalid AUTOPILOT_TICK_SEC",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := Config{Extras: tc.env}
			got, err := c.Growth()
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("Growth() err=%v want substring %q", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("Growth() unexpected err=%v", err)
			}
			if got != tc.want {
				t.Fatalf("Growth()=%+v want=%+v", got, tc.want)
			}
		})
	}
}
