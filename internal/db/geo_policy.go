package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"farms/internal/regions"
)

const AllocatorModeKey = "ALLOCATOR_MODE"

type geoReader interface {
	sqlQueryer
	studioReader
}

type RegionPolicy struct {
	RegionCode          string   `json:"region_code"`
	Enabled             bool     `json:"enabled"`
	Mode                string   `json:"mode"`
	ManualWeightPct     int      `json:"manual_weight_pct"`
	MinDailyPosts       int      `json:"min_daily_posts"`
	MaxDailyPosts       int      `json:"max_daily_posts"`
	DefaultTikTokFormat int      `json:"default_tiktok_format"`
	DefaultShortsFormat int      `json:"default_shorts_format"`
	AutoReplicateFrom   []string `json:"auto_replicate_from"`
	UpdatedAt           string   `json:"updated_at"`
}

func (p RegionPolicy) Format(platform string) int {
	if platform == "tiktok" {
		return p.DefaultTikTokFormat
	}
	return p.DefaultShortsFormat
}

func validAllocationMode(v string) bool { return v == "auto" || v == "manual" }
func validFormat(sec int) bool          { return sec == 40 || sec == 70 }

func allocatorMode(ctx context.Context, q studioReader, fallback string) (string, error) {
	var mode string
	err := q.QueryRowContext(ctx, "SELECT value FROM runtime_state WHERE key=?", AllocatorModeKey).Scan(&mode)
	if errors.Is(err, sql.ErrNoRows) {
		mode, err = fallback, nil
		if mode == "" {
			mode = "auto"
		}
	}
	if err != nil {
		return "", err
	}
	if !validAllocationMode(mode) {
		return "", errors.New("невідомий режим розподілу")
	}
	return mode, nil
}

func (s *Store) SetAllocatorMode(ctx context.Context, mode string, now time.Time) error {
	if !validAllocationMode(mode) {
		return errors.New("очікується auto або manual")
	}
	return s.SetRuntimeState(ctx, AllocatorModeKey, mode, now)
}

func regionPolicies(ctx context.Context, q sqlQueryer) ([]RegionPolicy, error) {
	rows, err := q.QueryContext(ctx, `SELECT region_code,enabled,mode,manual_weight_pct,min_daily_posts,max_daily_posts,
 default_tiktok_format,default_shorts_format,auto_replicate_from,updated_at FROM region_policies ORDER BY rowid`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []RegionPolicy
	for rows.Next() {
		var p RegionPolicy
		var sources string
		if err := rows.Scan(&p.RegionCode, &p.Enabled, &p.Mode, &p.ManualWeightPct, &p.MinDailyPosts, &p.MaxDailyPosts,
			&p.DefaultTikTokFormat, &p.DefaultShortsFormat, &sources, &p.UpdatedAt); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(sources), &p.AutoReplicateFrom); err != nil {
			return nil, err
		}
		list = append(list, p)
	}
	return list, rows.Err()
}

func (s *Store) RegionPolicies(ctx context.Context) ([]RegionPolicy, error) {
	return regionPolicies(ctx, s.reader)
}

func (p RegionPolicy) validate() error {
	if !validAllocationMode(p.Mode) || p.ManualWeightPct < 0 || p.ManualWeightPct > 100 {
		return errors.New("перевірте режим і вагу регіону (0–100 %)")
	}
	if p.MinDailyPosts < 1 || p.MaxDailyPosts > 20 || p.MinDailyPosts > p.MaxDailyPosts {
		return errors.New("межі каналу мають бути в діапазоні 1–20 постів на добу")
	}
	if !validFormat(p.DefaultTikTokFormat) || !validFormat(p.DefaultShortsFormat) {
		return errors.New("доступні формати 40 і 70 с")
	}
	seen := map[string]bool{p.RegionCode: true}
	for _, code := range p.AutoReplicateFrom {
		r, ok := regions.Lookup(code)
		if !ok || r.Status != "active" || r.Code != code || seen[code] {
			return errors.New("перевірте регіони для реплікації")
		}
		seen[code] = true
	}
	return nil
}

// Mutate one policy inside the same transaction that supplied its previous values.
func (s *Store) EditRegion(ctx context.Context, code string, now time.Time, edit func(*RegionPolicy) error) (RegionPolicy, error) {
	var out RegionPolicy
	err := s.WithWriteTx(ctx, func(c *sql.Conn) error {
		list, err := regionPolicies(ctx, c)
		if err != nil {
			return err
		}
		for _, p := range list {
			if p.RegionCode == code {
				out = p
			}
		}
		if out.RegionCode == "" {
			return sql.ErrNoRows
		}
		if err := edit(&out); err != nil {
			return err
		}
		if code != out.RegionCode {
			return errors.New("код регіону незмінний")
		}
		if err := out.validate(); err != nil {
			return err
		}
		if out.AutoReplicateFrom == nil {
			out.AutoReplicateFrom = []string{}
		}
		raw, err := json.Marshal(out.AutoReplicateFrom)
		if err != nil {
			return err
		}
		out.UpdatedAt = FormatTime(now)
		_, err = c.ExecContext(ctx, `UPDATE region_policies SET enabled=?,mode=?,manual_weight_pct=?,min_daily_posts=?,max_daily_posts=?,
 default_tiktok_format=?,default_shorts_format=?,auto_replicate_from=?,updated_at=? WHERE region_code=?`,
			out.Enabled, out.Mode, out.ManualWeightPct, out.MinDailyPosts, out.MaxDailyPosts, out.DefaultTikTokFormat, out.DefaultShortsFormat, string(raw), out.UpdatedAt, code)
		return err
	})
	return out, err
}

// ChannelAllocation stores independent value locks. Zero in the API releases the corresponding lock.
type ChannelAllocation struct {
	RegionCode     string `json:"region_code"`
	AllocationMode string `json:"allocation_mode"`
	LockDailyLimit int    `json:"lock_daily_limit"`
	LockFormatSec  int    `json:"lock_format_sec"`
}

func readChannelAllocation(ctx context.Context, q studioReader, id string) (ChannelAllocation, error) {
	var a ChannelAllocation
	err := q.QueryRowContext(ctx, `SELECT coalesce(region_code,''),allocation_mode,coalesce(lock_daily_limit,0),
 coalesce(lock_format_sec,0) FROM platform_accounts WHERE id=? AND platform IN ('youtube','tiktok')`, id).
		Scan(&a.RegionCode, &a.AllocationMode, &a.LockDailyLimit, &a.LockFormatSec)
	return a, err
}

type ChannelQuota struct {
	ChannelAllocation
	DailyLimit int      `json:"max_posts_per_day"`
	FormatSec  int      `json:"format_sec"`
	GlobalMode string   `json:"global_mode"`
	RegionMode string   `json:"region_mode"`
	Enabled    bool     `json:"enabled"`
	Markets    []string `json:"markets"`
}

func (s *Store) ChannelQuota(ctx context.Context, id, fallback string) (ChannelQuota, error) {
	var a ChannelQuota
	if fallback == "" {
		fallback = "auto"
	}
	err := s.reader.QueryRowContext(ctx, `SELECT coalesce(a.region_code,''),a.allocation_mode,coalesce(a.lock_daily_limit,0),
 coalesce(a.lock_format_sec,0),a.max_posts_per_day,coalesce(a.format_sec,0),coalesce((SELECT value FROM runtime_state WHERE key=?),?),
 coalesce(r.mode,''),coalesce(r.enabled,0) FROM platform_accounts a LEFT JOIN region_policies r ON r.region_code=a.region_code
 WHERE a.id=? AND a.platform IN ('youtube','tiktok')`, AllocatorModeKey, fallback, id).Scan(&a.RegionCode, &a.AllocationMode,
		&a.LockDailyLimit, &a.LockFormatSec, &a.DailyLimit, &a.FormatSec, &a.GlobalMode, &a.RegionMode, &a.Enabled)
	for _, r := range regions.All() {
		if r.Status == "active" {
			a.Markets = append(a.Markets, r.Code)
		}
	}
	return a, err
}

func (s *Store) GetChannelAllocation(ctx context.Context, id string) (ChannelAllocation, error) {
	return readChannelAllocation(ctx, s.reader, id)
}

func (s *Store) EditChannelAllocation(ctx context.Context, id string, now time.Time, edit func(*ChannelAllocation) error) (ChannelAllocation, error) {
	var out ChannelAllocation
	err := s.WithWriteTx(ctx, func(c *sql.Conn) error {
		var err error
		out, err = readChannelAllocation(ctx, c, id)
		if err != nil {
			return err
		}
		if err = edit(&out); err != nil {
			return err
		}
		r, ok := regions.Lookup(strings.TrimSpace(out.RegionCode))
		if !ok || r.Status != "active" {
			return errors.New("виберіть активний регіон")
		}
		out.RegionCode = r.Code
		if !validAllocationMode(out.AllocationMode) || out.LockDailyLimit < 0 || out.LockDailyLimit > 20 ||
			(out.LockFormatSec != 0 && !validFormat(out.LockFormatSec)) {
			return errors.New("перевірте режим, ліміт і формат каналу")
		}
		_, err = c.ExecContext(ctx, `UPDATE platform_accounts SET region_code=?1,allocation_mode=?2,
 lock_daily_limit=nullif(?3,0),lock_format_sec=nullif(?4,0),
 max_posts_per_day=coalesce(nullif(?3,0),max_posts_per_day),
 format_sec=coalesce(nullif(?4,0),format_sec,(SELECT CASE platform WHEN 'tiktok' THEN default_tiktok_format ELSE default_shorts_format END
 FROM region_policies WHERE region_code=?1)),updated_at=?5 WHERE id=?6`, out.RegionCode, out.AllocationMode,
			out.LockDailyLimit, out.LockFormatSec, FormatTime(now), id)
		return err
	})
	return out, err
}
