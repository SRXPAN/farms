package config

import (
	"path/filepath"
	"testing"
)

func TestSingBoxConfig(t *testing.T) {
	defaults, err := (Config{}).SingBox()
	if err != nil {
		t.Fatalf("defaults err=%v", err)
	}
	if defaults.BindHost != "127.0.0.1" || defaults.PortBase != 18100 || defaults.Path != "" {
		t.Fatalf("unexpected defaults: %+v", defaults)
	}

	for _, tc := range []struct {
		name string
		env  map[string]string
		want SingBoxConfig
		bad  bool
	}{
		{
			name: "valid localhost and bounds",
			env: map[string]string{
				"SINGBOX_PATH":      "./tools/sing-box/sing-box.exe",
				"SINGBOX_BIND_HOST": "localhost",
				"SINGBOX_PORT_BASE": "1024",
			},
			want: SingBoxConfig{
				Path:     filepath.Clean("./tools/sing-box/sing-box.exe"),
				BindHost: "localhost",
				PortBase: 1024,
			},
		},
		{
			name: "valid lan ip and max port",
			env: map[string]string{
				"SINGBOX_BIND_HOST": "192.168.1.10",
				"SINGBOX_PORT_BASE": "60000",
			},
			want: SingBoxConfig{BindHost: "192.168.1.10", PortBase: 60000},
		},
		{
			name: "valid ipv6 loopback",
			env:  map[string]string{"SINGBOX_BIND_HOST": "::1"},
			want: SingBoxConfig{BindHost: "::1", PortBase: 18100},
		},
		{
			name: "invalid bind host",
			env:  map[string]string{"SINGBOX_BIND_HOST": "proxy.example.com"},
			bad:  true,
		},
		{
			name: "port too low",
			env:  map[string]string{"SINGBOX_PORT_BASE": "1023"},
			bad:  true,
		},
		{
			name: "port too high",
			env:  map[string]string{"SINGBOX_PORT_BASE": "60001"},
			bad:  true,
		},
		{
			name: "port non numeric",
			env:  map[string]string{"SINGBOX_PORT_BASE": "abc"},
			bad:  true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := Config{Extras: tc.env}
			got, err := c.SingBox()
			if (err != nil) != tc.bad {
				t.Fatalf("SingBox() err=%v wantBad=%v", err, tc.bad)
			}
			if !tc.bad && got != tc.want {
				t.Fatalf("SingBox()=%+v want=%+v", got, tc.want)
			}
		})
	}
}

func TestSingBoxConfigInValidate(t *testing.T) {
	base := Config{
		HardwareDevice:      "auto",
		LLMProvider:         "gemini",
		LLMBaseURL:          DefaultLLMBaseURL("gemini"),
		LLMAPIKey:           "test-key",
		LLMModel:            "gemini-2.5-flash",
		JitterMinMinutes:    -15,
		JitterMaxMinutes:    25,
		DiskMinFreeGB:       15,
		HTTPAddr:            "127.0.0.1:8080",
		TTSProvider:         "auto",
		FFMPEGEncoder:       "auto",
		OutboxRetentionDays: 7,
		BackupKeepCount:     14,
		Extras:              map[string]string{"SINGBOX_BIND_HOST": "invalid.host"},
	}
	if errs := base.Validate(); len(errs) == 0 {
		t.Fatal("expected validation error for invalid SINGBOX_BIND_HOST")
	}
	base.Extras["SINGBOX_BIND_HOST"] = "127.0.0.1"
	base.Extras["SINGBOX_PORT_BASE"] = "18200"
	if errs := base.Validate(); len(errs) != 0 {
		t.Fatalf("unexpected validation errors: %v", errs)
	}
}
