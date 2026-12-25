package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"farms/internal/regions"
)

// ChannelPassport is what ties a channel to one network identity and one audience: proxy, region,
// brand (with its language and timezone). Automation reads it; only the owner changes it.
type ChannelPassport struct {
	ChannelID   string `json:"channel_id"`
	Platform    string `json:"platform"`
	Handle      string `json:"handle"`
	PublishMode string `json:"publish_mode"`
	DeviceID    string `json:"device_id"`
	DeviceLabel string `json:"device_label"`
	// PhoneChannels are the other channels on the same phone; they share its proxy.
	PhoneChannels []string `json:"phone_channels"`

	BrandID    string `json:"brand_id"`
	BrandName  string `json:"brand_name"`
	Language   string `json:"language"`
	Timezone   string `json:"timezone"`
	RegionCode string `json:"region_code"` // channel region, "" until GeoROI or the owner sets it
	Geo        string `json:"geo"`         // region_code, else the brand's market as a known region

	ProxyKey    string `json:"proxy_key"`
	ProxyScope  string `json:"proxy_scope"` // channel | phone | ""
	ProxyStatus string `json:"proxy_status"`
	ProxyIP     string `json:"proxy_ip"`

	AccountStatus string  `json:"account_status"`
	SessionStatus string  `json:"session_status"`
	State         string  `json:"state"` // active | needs_login | paused | banned | warmup | new | needs_action
	BannedAt      *string `json:"banned_at"`
	BannedReason  string  `json:"banned_reason"`
	// Waiting counts scheduled publications that stay on the channel while it is banned.
	Waiting int `json:"waiting"`

	Mission  ChannelMission `json:"mission"`
	Campaign *Campaign      `json:"campaign"`
}

const passportSQL = `
SELECT a.id, a.platform, a.handle,
 CASE WHEN adb.device_id IS NOT NULL THEN 'adb_android'
      WHEN a.execution_mode='official_api' AND a.platform IN ('instagram','threads') THEN 'official_api'
      ELSE a.publish_mode END,
 coalesce(adb.device_id,''), coalesce(nullif(d.label,''), d.model, d.serial, ''),
 b.id, b.name, b.language, b.target_timezone, b.market_country, coalesce(a.region_code,''),
 CASE WHEN adb.device_id IS NOT NULL THEN coalesce(d.proxy_env_key,'') ELSE a.proxy_env_key END,
 a.account_status, a.session_status, a.banned_at, a.banned_reason,
 (SELECT count(*) FROM publications p WHERE p.account_id=a.id AND p.status='SCHEDULED')
FROM platform_accounts a JOIN brands b ON b.id=a.brand_id
LEFT JOIN account_device_bindings adb ON adb.account_id=a.id
LEFT JOIN android_devices d ON d.id=adb.device_id`

func readPassport(ctx context.Context, q studioReader, id string) (ChannelPassport, error) {
	var p ChannelPassport
	var market string
	err := q.QueryRowContext(ctx, passportSQL+` WHERE a.id=?`, id).Scan(&p.ChannelID, &p.Platform, &p.Handle, &p.PublishMode,
		&p.DeviceID, &p.DeviceLabel, &p.BrandID, &p.BrandName, &p.Language, &p.Timezone, &market, &p.RegionCode,
		&p.ProxyKey, &p.AccountStatus, &p.SessionStatus, &p.BannedAt, &p.BannedReason, &p.Waiting)
	if errors.Is(err, sql.ErrNoRows) {
		return p, fmt.Errorf("канал %q не знайдено", id)
	}
	if err != nil {
		return p, err
	}
	p.Geo = p.RegionCode
	if r, ok := regions.Lookup(market); ok && p.Geo == "" {
		p.Geo = r.Code
	}
	switch {
	case p.ProxyKey == "":
	case p.DeviceID != "":
		p.ProxyScope = "phone"
	default:
		p.ProxyScope = "channel"
	}
	p.State = channelState(p.AccountStatus, p.SessionStatus, p.PublishMode)
	if p.Mission, err = readMission(ctx, q, id); err != nil {
		return p, err
	}
	if p.Campaign, err = activeCampaign(ctx, q, id); err != nil {
		return p, err
	}
	p.ProxyStatus = ProxyActive
	if p.ProxyKey != "" {
		var ip string
		err := q.QueryRowContext(ctx, `SELECT status, last_ip FROM proxy_states WHERE env_key=?`, p.ProxyKey).Scan(&p.ProxyStatus, &ip)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return p, err
		}
		p.ProxyIP = ip
	}
	return p, nil
}

// channelState is the single status a channel shows: a ban or pause outranks a missing login,
// so a channel is never "active" and "needs login" at once.
func channelState(account, session, mode string) string {
	switch account {
	case "BANNED":
		return "banned"
	case "COOLDOWN":
		return "paused"
	case "NEEDS_HUMAN":
		return "needs_action"
	case "NEW":
		return "new"
	}
	// Same rule as FW.needsLogin: a PAUSED session follows the account status, which is reported above.
	automated := mode == "camoufox" || mode == "adb_android"
	if automated && session != "" && session != "ACTIVE" && session != "VALID" && session != "PAUSED" {
		return "needs_login"
	}
	if account == "WARMING_UP" {
		return "warmup"
	}
	return "active"
}

// ChannelPassport returns the passport of one channel with the phone's other channels.
func (s *Store) ChannelPassport(ctx context.Context, id string) (ChannelPassport, error) {
	p, err := readPassport(ctx, s.reader, id)
	if err != nil || p.DeviceID == "" {
		p.PhoneChannels = []string{}
		return p, err
	}
	rows, err := s.reader.QueryContext(ctx, `SELECT account_id FROM account_device_bindings WHERE device_id=? AND account_id!=? ORDER BY account_id`,
		p.DeviceID, id)
	if err != nil {
		return p, err
	}
	defer rows.Close()
	p.PhoneChannels = []string{}
	for rows.Next() {
		var other string
		if err := rows.Scan(&other); err != nil {
			return p, err
		}
		p.PhoneChannels = append(p.PhoneChannels, other)
	}
	return p, rows.Err()
}

// MissionSummary is the compact mission view of a channel for the farm canvas and lists.
type MissionSummary struct {
	ChannelID    string    `json:"channel_id"`
	DeviceID     string    `json:"device_id"`
	Mission      string    `json:"mission"`
	BaseMission  string    `json:"base_mission"`
	Priority     int       `json:"priority"`
	BasePriority int       `json:"base_priority"`
	State        string    `json:"state"`
	BannedReason string    `json:"banned_reason"`
	ProxyKey     string    `json:"proxy_key"`
	ProxyStatus  string    `json:"proxy_status"`
	Campaign     *Campaign `json:"campaign"`
}

// MissionSummaries returns the mission view of every channel in one pass.
func (s *Store) MissionSummaries(ctx context.Context) ([]MissionSummary, error) {
	rows, err := s.reader.QueryContext(ctx, `
SELECT a.id, coalesce(adb.device_id,''), a.mission, a.base_mission, a.priority, a.base_priority,
 a.account_status, a.session_status,
 CASE WHEN adb.device_id IS NOT NULL THEN 'adb_android' ELSE a.publish_mode END, a.banned_reason,
 CASE WHEN adb.device_id IS NOT NULL THEN coalesce(d.proxy_env_key,'') ELSE a.proxy_env_key END,
 coalesce((SELECT status FROM proxy_states ps WHERE ps.env_key=CASE WHEN adb.device_id IS NOT NULL
   THEN coalesce(d.proxy_env_key,'') ELSE a.proxy_env_key END),'active')
FROM platform_accounts a LEFT JOIN account_device_bindings adb ON adb.account_id=a.id
LEFT JOIN android_devices d ON d.id=adb.device_id ORDER BY a.priority, a.id`)
	if err != nil {
		return nil, err
	}
	out := []MissionSummary{}
	for rows.Next() {
		var m MissionSummary
		var account, session, mode string
		if err := rows.Scan(&m.ChannelID, &m.DeviceID, &m.Mission, &m.BaseMission, &m.Priority, &m.BasePriority,
			&account, &session, &mode, &m.BannedReason, &m.ProxyKey, &m.ProxyStatus); err != nil {
			rows.Close()
			return nil, err
		}
		m.State = channelState(account, session, mode)
		out = append(out, m)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return nil, err
	}
	camps, err := s.reader.QueryContext(ctx, `SELECT `+campaignColumns+` FROM channel_campaigns c
 JOIN platform_accounts a ON a.id=c.channel_id WHERE c.active=1`)
	if err != nil {
		return nil, err
	}
	defer camps.Close()
	byID := map[string]*Campaign{}
	for camps.Next() {
		c, err := scanCampaign(camps)
		if err != nil {
			return nil, err
		}
		byID[c.ChannelID] = &c
	}
	for i := range out {
		out[i].Campaign = byID[out[i].ChannelID]
	}
	return out, camps.Err()
}

// ActiveRegions lists the markets a channel may be moved to (code and timezone).
func ActiveRegions() []regions.Region {
	var out []regions.Region
	for _, r := range regions.All() {
		if r.Status == "active" {
			out = append(out, r)
		}
	}
	return out
}

func normalizeRegion(code string) (string, error) {
	code = strings.TrimSpace(code)
	if code == "" {
		return "", nil
	}
	r, ok := regions.Lookup(code)
	if !ok || r.Status != "active" {
		return "", errors.New("виберіть активний регіон (US, UK, DE, FR)")
	}
	return r.Code, nil
}
