package server

import (
	"strings"
	"testing"
	"time"
)

func TestProducerWeeklyLocalDelivery(t *testing.T) {
	s, call, topic, _ := workbench(t)
	api := newBotAPI(t, s)
	api.names["123:local_test"] = "test_bot"
	for k, v := range map[string]string{"TELEGRAM_API_URL": api.URL, "TELEGRAM_BOT_TOKEN": "123:local_test", "TELEGRAM_CHAT_ID": "123", "TELEGRAM_DIGEST_ENABLED": "true", "TELEGRAM_QUIET_MODE": "false", "TELEGRAM_DIGEST_TZ": "Europe/Kyiv", "TELEGRAM_DIGEST_HOUR": "10"} {
		t.Setenv(k, v)
	}
	c, err := s.loadConfig()
	set, e := c.Telegram()
	if err != nil || e != nil || set.API != api.URL || c.TelegramBotToken != "123:local_test" {
		t.Fatal("local fixture is not isolated")
	}
	yes := true
	if err = s.note(t.Context(), telegramTest, testState{At: "fixture", Received: &yes}); err != nil {
		t.Fatal(err)
	}
	path := "/api/brands/" + topic.BrandID + "/producer-digest"
	call("PUT", path, map[string]bool{"enabled": true}, 200)
	link := "http://127.0.0.1:8080/?weekly=1#analytics"
	tick := s.weeklyTick(link)
	at := time.Date(2026, 12, 28, 7, 30, 0, 0, time.UTC)
	tick(t.Context(), at)
	if len(api.sent) != 0 {
		t.Fatal("too early")
	}
	tick(t.Context(), at.Add(3*time.Hour))
	s.weeklyTick(link)(t.Context(), at.Add(4*time.Hour))
	if len(api.sent) != 1 || !strings.Contains(api.sent[0], link) {
		t.Fatal("weekly delivery")
	}
	call("GET", "/api/producer-weekly", nil, 200)
	t.Setenv("TELEGRAM_CHAT_ID", "456")
	tick(t.Context(), at.AddDate(0, 0, 7).Add(3*time.Hour))
	if len(api.sent) != 1 {
		t.Fatal("changed recipient")
	}
	call("PUT", path, map[string]bool{"enabled": false}, 200)
}
