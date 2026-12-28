package config

import (
	"slices"
	"testing"
)

func TestTelegramPeopleFailClosed(t *testing.T) {
	for raw, want := range map[string][]TelegramPerson{
		"":                        nil,
		"101":                     {{ID: 101}}, // a list from an older version only looks
		"101:view, 202:control":   {{ID: 101}, {ID: 202, Control: true}},
		"abc":                     nil,
		"101:control, abc":        nil,
		"101:control,":            nil,
		"101:owner":               nil,
		"101:control:view":        nil,
		"-100123:control":         nil,
		"0":                       nil,
		"101:view,101:control":    nil,
		"99999999999999999999999": nil,
	} {
		got, err := Config{Extras: map[string]string{"TELEGRAM_ALLOWED_USER_IDS": raw}}.Telegram()
		if !slices.Equal(got.People, want) || (err != nil) != (raw != "" && want == nil) {
			t.Errorf("%q: %+v %v", raw, got.People, err)
		}
		if want != nil {
			again, err := telegramPeople(FormatTelegramPeople(want))
			if err != nil || !slices.Equal(again, want) {
				t.Errorf("%q: %+v %v", raw, again, err)
			}
		}
	}
}

func TestTelegramServerStaysOnThisComputer(t *testing.T) {
	for raw, want := range map[string]string{
		"": "https://api.telegram.org", "http://127.0.0.1:8081/": "http://127.0.0.1:8081", "http://[::1]:8081": "http://[::1]:8081",
		"https://api.example.com": "", "http://192.168.1.5:8081": "", "http://localhost.example.com": "", "http://127.0.0.1:8081/x": "",
		"http://127.0.0.1@evil.example:80": "", "http://localhost:8081": "",
	} {
		got, err := Config{Extras: map[string]string{"TELEGRAM_API_URL": raw}}.Telegram()
		if got.API != want || (err != nil) != (want == "") {
			t.Errorf("%q: %q %v", raw, got.API, err)
		}
	}
	got, err := Config{Extras: map[string]string{"TELEGRAM_MUTED_EVENTS": "videos, autopilot"}}.Telegram()
	if err != nil || !slices.Equal(got.Muted, []string{"videos", "autopilot"}) {
		t.Error(got, err)
	}
	if got, err = (Config{Extras: map[string]string{"TELEGRAM_MUTED_EVENTS": "videos,disk"}}).Telegram(); err == nil || got.Muted != nil {
		t.Error("невідома група подій вимкнула сповіщення", got)
	}
}
