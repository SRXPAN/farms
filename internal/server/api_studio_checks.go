package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"farms/internal/db"
)

// Match the three independent controls on the wall, keeping unreviewed shots out of the accepted count.
func shotVerdict(sh studioShot, st db.StudioBrand) string {
	switch {
	case sh.IsClean != nil && !*sh.IsClean:
		return "rejected"
	case sh.DurationMs < int64(st.ShotMinMs) || sh.DurationMs > int64(st.ShotMaxMs):
		return "rejected"
	case !st.StockSearch && slices.Contains([]string{"commons", "pexels", "pixabay"}, sh.Source):
		return "excluded"
	case sh.Distance >= 0 && sh.Distance <= st.HashDistance:
		return "duplicate_hash"
	case sh.IsClean == nil:
		return "pending"
	}
	return "accepted"
}

func (s *Server) testScout(ctx context.Context, sc studioScope, st db.StudioBrand, fields map[string]json.RawMessage, out *studioTest) error {
	topics, err := s.opts.Store.ListTopics(ctx)
	if err != nil {
		return err
	}
	var topic string
	if raw, ok := fields["topic_id"]; ok && json.Unmarshal(raw, &topic) != nil {
		return errors.New("некоректна тема")
	}
	counts := map[string]int{"accepted": 0, "duplicate": 0, "short": 0, "long": 0, "rejected": 0, "pending": 0, "excluded": 0}
	total := 0
	for _, t := range topics {
		if t.BrandID != sc.Brand.ID || (topic != "" && topic != t.ID) {
			continue
		}
		shots, err := s.studioShots(ctx, t.ID)
		if err != nil {
			return err
		}
		total += len(shots)
		for _, shot := range shots {
			key := shotVerdict(shot, st)
			switch {
			case key == "duplicate_hash":
				key = "duplicate"
			case shot.DurationMs < int64(st.ShotMinMs):
				key = "short"
			case shot.DurationMs > int64(st.ShotMaxMs):
				key = "long"
			}
			counts[key]++
		}
	}
	out.add("Плани", total > 0, fmt.Sprintf("%d перевірено", total))
	out.add("Прийнято", counts["accepted"] > 0, fmt.Sprint(counts["accepted"]))
	out.add("Дублі", true, fmt.Sprint(counts["duplicate"]))
	out.add("Поза діапазоном", true, fmt.Sprint(counts["short"]+counts["long"]))
	out.Data = counts
	return nil
}

func (s *Server) testPhone(ctx context.Context, sc studioScope, fields map[string]json.RawMessage, out *studioTest) error {
	dev, err := s.opts.Store.GetDevice(ctx, sc.ID)
	if err != nil {
		return err
	}
	draft := db.DeviceMetaUpdate{ProxyEnvKey: dev.ProxyEnvKey, WiFiProxyHost: dev.WiFiProxyHost, WiFiProxyPort: dev.WiFiProxyPort}
	raw, _ := pick(fields, otherKeys["phone"])
	if err := json.Unmarshal(raw, &draft); err != nil {
		return errors.New("некоректні параметри телефону")
	}
	if err := db.ValidateDeviceProxy(draft); err != nil {
		out.add("Маршрут", false, err.Error())
		return nil
	}
	expected := ""
	if draft.WiFiProxyHost != "" {
		expected = fmt.Sprintf("%s:%d", strings.TrimSpace(draft.WiFiProxyHost), draft.WiFiProxyPort)
	}
	if draft.ProxyEnvKey != "" {
		route, exists := s.singboxStatus().listeners[dev.ID]
		matches := exists && route.ProxyEnvKey == draft.ProxyEnvKey && route.ListenPort == draft.WiFiProxyPort
		out.add("sing-box", matches, map[bool]string{true: "Є маршрут", false: "Маршрут неактивний"}[matches])
	}
	probe, err := s.deviceService().Probe(ctx, dev, expected)
	if err != nil {
		out.add("ADB", false, err.Error())
		return nil
	}
	out.add("ADB", true, "На зв’язку")
	out.Data = map[string]any{"id": dev.ID, "status": dev.Status, "battery_pct": probe["battery_pct"],
		"temperature_c": probe["temperature_c"], "proxy_matches": probe["proxy_matches"]}
	return nil
}
