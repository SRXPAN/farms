package server

import (
	"context"
	"net/url"
	"slices"
	"strings"
	"time"

	"farms/internal/db"
)

// rampStep is one bar of the Ramp-Up stairs, as orchestrator.EffectiveWarmup applies it.
type rampStep struct {
	From   int    `json:"from_day"`
	To     int    `json:"to_day"` // 0: open end
	PerDay int    `json:"per_day"`
	Gap    int    `json:"gap_days"`
	Label  string `json:"label"`
}

func (s *Server) studioChannel(ctx context.Context, sc studioScope, out *studioNode) error {
	accounts, err := s.opts.Store.PublisherAccounts(ctx, "")
	if err != nil {
		return err
	}
	i := slices.IndexFunc(accounts, func(a db.PublisherAccount) bool { return a.ID == sc.ID })
	if i < 0 {
		return errNotFound("канал не знайдено")
	}
	a := accounts[i]
	mask, err := s.opts.Store.GetPostingHours(ctx, a.ID)
	if err != nil {
		return err
	}
	custom := mask != ""
	if !custom {
		mask = windowMask(a.PostingWindowStart, a.PostingWindowEnd)
	}
	out.Settings = map[string]any{"max_posts_per_day": a.MaxPostsPerDay, "posting_window_start": a.PostingWindowStart,
		"posting_window_end": a.PostingWindowEnd, "cta_mode": a.CTAMode, "week_mask": mask, "warmup_days": a.WarmupDays}
	out.Caps = map[string]any{"cta_modes": []string{"bio_link", "dm_keyword", "search_phrase", "pinned_comment", "link_sticker", "none"},
		"max_posts": 20, "max_warmup_days": 30}
	offers, err := s.opts.Store.ListBrandOffers(ctx, a.BrandID, true)
	if err != nil {
		return err
	}
	tz := sc.Brand.TargetTimezone
	if tz == "" {
		tz = "UTC"
	}
	out.Input = map[string]any{
		"account": map[string]any{"id": a.ID, "handle": a.Handle, "platform": a.Platform, "status": a.AccountStatus,
			"brand_name": sc.Brand.Name, "publish_mode": a.Mode, "session_status": a.Session,
			"default_visibility": a.Visibility, "proxy_env_key": a.ProxyKey},
		"timezone": tz, "custom_hours": custom,
	}
	if a.Platform == "youtube" || a.Platform == "tiktok" {
		cfg, err := s.loadConfig()
		if err != nil {
			return err
		}
		quota, err := s.opts.Store.ChannelQuota(ctx, a.ID, cfg.AllocatorMode)
		if err != nil {
			return err
		}
		out.Input["allocation"] = quota
	}
	out.Output = map[string]any{
		"ramp": ramp(a.PlatformAccount, time.Now()), "offers": offers,
		"bio": map[string]any{"slug": sc.Brand.Slug, "name": sc.Brand.Name, "offer_url": sc.Brand.OfferURL, "cta_text": sc.Brand.CTAText},
	}
	return nil
}

// windowMask draws the classic posting window into the weekly grid: every day, the hours it touches.
func windowMask(start, end string) string {
	from, to := hourOf(start, 9), hourOf(end, 21)
	if strings.HasSuffix(strings.TrimSpace(end), ":00") || to == 0 {
		to-- // 21:00 closes before the 21h cell
	}
	if to < from {
		from, to = 9, 20
	}
	b := []byte(strings.Repeat("0", 168))
	for d := 0; d < 7; d++ {
		for h := max(0, from); h <= min(23, to); h++ {
			b[d*24+h] = '1'
		}
	}
	return string(b)
}

func hourOf(hhmm string, def int) int {
	t, err := time.Parse("15:04", strings.TrimSpace(hhmm))
	if err != nil {
		return def
	}
	return t.Hour()
}

// ramp mirrors orchestrator.EffectiveWarmup: half the days at one post per two days, the rest at
// one a day, then the channel's own limit.
func ramp(a db.PlatformAccount, now time.Time) map[string]any {
	days := a.WarmupDays
	half := max(1, days/2)
	steps := []rampStep{}
	if days > 0 {
		steps = append(steps, rampStep{1, half, 1, 2, "1 / 2 дні"})
		if days > half {
			steps = append(steps, rampStep{half + 1, days, 1, 1, "1 / день"})
		}
	}
	steps = append(steps, rampStep{days + 1, 0, max(1, a.MaxPostsPerDay), 1, "Максимум"})
	day := 0
	if a.AccountStatus == "WARMING_UP" {
		day = 1
		if a.WarmupStartedAt != nil {
			if started, err := time.Parse(time.RFC3339, strings.TrimSpace(*a.WarmupStartedAt)); err == nil {
				day = max(1, int(now.Sub(started)/(24*time.Hour))+1)
			}
		}
	} else if a.AccountStatus == "ACTIVE" {
		day = days + 1
	}
	return map[string]any{"days": days, "day": day, "status": a.AccountStatus, "steps": steps}
}

func (s *Server) studioPhone(ctx context.Context, sc studioScope, out *studioNode) error {
	list, err := s.opts.Store.ListDevices(ctx)
	if err != nil {
		return err
	}
	i := slices.IndexFunc(list, func(d db.AndroidDeviceView) bool { return d.ID == sc.ID })
	if i < 0 {
		return errNotFound("пристрій не знайдено")
	}
	d := list[i]
	cfg, _ := s.loadConfig()
	limits, _ := cfg.Android()
	upstream := ""
	if d.ProxyEnvKey != "" {
		if raw, ok := cfg.LookupSecret(d.ProxyEnvKey); ok {
			if u, err := url.Parse(strings.TrimSpace(raw)); err == nil && u.Scheme != "" && u.Hostname() != "" {
				upstream = u.Scheme + "://" + u.Host
			}
		}
	}
	box, _ := cfg.SingBox()
	gateway := s.singboxStatus()
	listener, configured := gateway.listeners[d.ID]
	routeReady := configured && listener.ProxyEnvKey == d.ProxyEnvKey && listener.ListenPort == d.WiFiProxyPort && d.WiFiProxyHost != ""
	out.Settings = map[string]any{"label": d.Label, "geo_tag": d.GeoTag, "proxy_env_key": d.ProxyEnvKey,
		"wifi_proxy_host": d.WiFiProxyHost, "wifi_proxy_port": d.WiFiProxyPort}
	out.Caps = map[string]any{"min_battery_pct": limits.MinBatteryPct, "max_temp_c": limits.MaxTempC, "adb": limits.AllowExperimental}
	screenshot := ""
	if d.HasScreenshot && s.screenshotPath(d.LastScreenshot) != "" {
		screenshot = "/media/devices/" + d.ID
	}
	accounts := d.Accounts
	if accounts == nil {
		accounts = []db.AccountBindingSummary{}
	}
	out.Input = map[string]any{"device": d.AndroidDevice, "accounts": accounts}
	out.Output = map[string]any{"screenshot": screenshot,
		"proxy": map[string]any{"env_key": d.ProxyEnvKey, "upstream": upstream, "wifi_host": d.WiFiProxyHost, "wifi_port": d.WiFiProxyPort,
			"bind_host": box.BindHost, "port_base": box.PortBase, "gateway": gateway, "geo": d.GeoTag, "route_ready": routeReady, "listen_port": listener.ListenPort}}
	return nil
}

func (s *Server) studioAnalytics(ctx context.Context, sc studioScope, out *studioNode) error {
	u3, err := s.opts.Store.GetStudioU3(ctx, sc.Brand.ID)
	if err != nil {
		return err
	}
	rules, _ := s.opts.Store.ListReplicationRules(ctx)
	if rules == nil {
		rules = []db.ReplicationRule{}
	}
	econ, _ := s.opts.Store.Economics(ctx, "", time.Now())
	acctBrand := map[string]string{}
	if accts, err := s.opts.Store.ListAccounts(ctx, ""); err == nil {
		for _, a := range accts {
			acctBrand[a.ID] = a.BrandID
		}
	}
	var views, clicks int64
	var revenueCents, costMicro int64
	for _, row := range econ.Accounts {
		if sc.Brand.ID != "" && acctBrand[row.ID] != sc.Brand.ID {
			continue
		}
		views += row.Views
		clicks += row.Clicks
		revenueCents += row.CPA + row.Payout
		if row.Proxy != nil {
			costMicro += *row.Proxy * 10000
		}
		if row.Fixed != nil {
			costMicro += *row.Fixed * 10000
		}
		costMicro += row.API
	}
	revenueMicro := revenueCents * 10000
	out.Settings = map[string]any{"shield_min_views": u3.ShieldMinViews}
	out.Caps = map[string]any{"brands": sc.Brands}
	out.Input = map[string]any{"rules": rules}
	out.Output = map[string]any{"funnel": map[string]any{
		"views": views, "clicks": clicks, "revenue_usd": float64(revenueMicro) / 1e6,
		"cost_usd": float64(costMicro) / 1e6, "net_usd": float64(revenueMicro-costMicro) / 1e6,
	}}
	return nil
}
