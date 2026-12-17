package config

import "testing"

func TestPotProviderURL(t *testing.T) {
	for _, tc := range []struct {
		name string
		raw  string
		want string
		bad  bool
	}{
		{name: "empty", raw: "", want: "", bad: false},
		{name: "spaces", raw: "   ", want: "", bad: false},
		{name: "valid http", raw: "http://127.0.0.1:4416", want: "http://127.0.0.1:4416", bad: false},
		{name: "valid https", raw: "https://pot.example.local:8443/base", want: "https://pot.example.local:8443/base", bad: false},
		{name: "invalid scheme", raw: "ftp://127.0.0.1:4416", bad: true},
		{name: "missing host", raw: "http:///path", bad: true},
		{name: "invalid url", raw: "://bad", bad: true},
		{name: "user pass creds", raw: "http://user:pass@127.0.0.1:4416", bad: true},
		{name: "user only creds", raw: "https://user@127.0.0.1:4416", bad: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := Config{Extras: map[string]string{"YTDLP_POT_PROVIDER_URL": tc.raw}}
			got, err := c.PotProviderURL()
			if (err != nil) != tc.bad {
				t.Fatalf("PotProviderURL(%q) err=%v wantBad=%v", tc.raw, err, tc.bad)
			}
			if !tc.bad && got != tc.want {
				t.Fatalf("PotProviderURL(%q)=%q want=%q", tc.raw, got, tc.want)
			}
		})
	}
}

func TestPotProviderURLInValidate(t *testing.T) {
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
		Extras:              map[string]string{"YTDLP_POT_PROVIDER_URL": "http://u:p@127.0.0.1:4416"},
	}
	if errs := base.Validate(); len(errs) == 0 {
		t.Fatal("expected validation error for credentials in YTDLP_POT_PROVIDER_URL")
	}
	base.Extras["YTDLP_POT_PROVIDER_URL"] = "http://127.0.0.1:4416"
	if errs := base.Validate(); len(errs) != 0 {
		t.Fatalf("unexpected validation errors: %v", errs)
	}
}
