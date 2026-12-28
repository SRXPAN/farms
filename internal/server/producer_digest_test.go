package server

import (
	"farms/internal/config"
	"testing"
	"time"
)

func TestProducerWeeklyConsent(t *testing.T) {
	c := config.Config{TelegramChatID: "123", TelegramBotToken: "fake", Extras: map[string]string{"TELEGRAM_DIGEST_HOUR": "10", "TELEGRAM_DIGEST_TZ": "Europe/Kyiv", "TELEGRAM_DIGEST_ENABLED": "true"}}
	yes := true
	test := testState{At: "test", Received: &yes}
	at := time.Date(2026, 12, 28, 7, 30, 0, 0, time.UTC)
	if weeklyDue(c, at) || !weeklyDue(c, at.Add(3*time.Hour)) {
		t.Fatal("hour or late startup")
	}
	c.Extras["TELEGRAM_QUIET_MODE"] = "true"
	if weeklyDue(c, at.Add(3*time.Hour)) {
		t.Fatal("quiet")
	}
	key := weeklyRecipient(c, test)
	if key == "" || weeklyRecipient(c, testState{}) != "" {
		t.Fatal("confirmation")
	}
	c.TelegramChatID = "456"
	if weeklyRecipient(c, test) == key {
		t.Fatal("recipient changed")
	}
	c.TelegramBotToken = ""
	if weeklyRecipient(c, test) != "" {
		t.Fatal("disconnected")
	}
	s, call, topic, _ := workbench(t)
	for i := range 2 {
		ok, err := claimWeekly(t.Context(), s.opts.Store, topic.BrandID, "2026-12-21", at)
		if err != nil || ok != (i == 0) {
			t.Fatal(ok, err)
		}
	}
	base := "/api/brands/" + topic.BrandID + "/producer-"
	call("GET", base+"week", nil, 200)
	call("GET", base+"signals", nil, 200)
	call("GET", base+"economy", nil, 200)
	call("PUT", base+"digest", map[string]bool{"enabled": true}, 409)
	call("GET", base+"week?at=2999-01-01T00:00:00Z", nil, 400)
}
