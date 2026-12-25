package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

// CloneLane is one channel's unspent share of today's replication budget.
type CloneLane struct {
	AccountID, BrandID, Platform, RegionCode, Language string
	FormatSec, Remaining                               int
	From                                               []string
}

// A target topic does not need its own autopilot subscription to finish a paid-for clone.
func (s *Store) HasGeoClones(ctx context.Context) (bool, error) {
	var pending bool
	err := s.reader.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM variants v JOIN brands b ON b.id=v.brand_id
 JOIN platform_accounts pa ON pa.brand_id=b.id WHERE v.geo_source_publication IS NOT NULL AND b.status='ACTIVE'
 AND v.status IN ('MUTATED','RENDERED','READY') AND v.storyboard_hold=0 AND pa.account_status IN ('ACTIVE','WARMING_UP')
 AND `+geoEligible+` AND NOT EXISTS(SELECT 1 FROM publications p WHERE p.variant_id=v.id AND p.account_id=pa.id AND p.status!='SUPERSEDED'))`).Scan(&pending)
	return pending, err
}

func (s *Store) CloneLanes(ctx context.Context, now time.Time) ([]CloneLane, error) {
	return s.CloneLanesForMode(ctx, now, "auto")
}

// An env change on restart can disable implicit replication even after a daily plan was saved.
func (s *Store) CloneLanesForMode(ctx context.Context, now time.Time, fallback string) ([]CloneLane, error) {
	mode, err := allocatorMode(ctx, s.reader, fallback)
	if err != nil || mode != "auto" {
		return nil, err
	}
	return cloneLanes(ctx, s.reader, now)
}

func cloneLanes(ctx context.Context, q sqlQueryer, now time.Time) ([]CloneLane, error) {
	start := now.UTC().Truncate(24 * time.Hour)
	rows, err := q.QueryContext(ctx, `SELECT a.id,a.brand_id,a.platform,a.region_code,b.language,a.format_sec,r.auto_replicate_from,
 d.replication_slots-(SELECT count(*) FROM variants v WHERE v.geo_source_publication IS NOT NULL AND v.created_at>=?1
 AND json_extract(v.geo_targets,'$[0]')=a.id) remaining
 FROM platform_accounts a JOIN brands b ON b.id=a.brand_id JOIN region_policies r ON r.region_code=a.region_code
 JOIN allocator_runs d ON d.id=(SELECT id FROM allocator_runs WHERE account_id=a.id AND date>=?1 AND date<=?2
 ORDER BY date DESC,id DESC LIMIT 1)
 WHERE b.status='ACTIVE' AND a.account_status='ACTIVE' AND a.health_status='HEALTHY' AND a.allocation_mode='auto'
 AND d.region_code=r.region_code AND d.platform=a.platform AND d.new_limit=a.max_posts_per_day AND d.format_sec=a.format_sec AND d.overridden_by_manual=0
 AND a.lock_format_sec IS NULL AND a.lock_daily_limit IS NULL AND r.enabled=1 AND r.mode='auto' AND d.replication_slots>0
 AND `+geoTunableSQL("a")+`
 AND coalesce((SELECT value FROM runtime_state WHERE key='ALLOCATOR_MODE'),'auto')='auto'
 ORDER BY remaining DESC,d.profit_score DESC,a.id`, FormatTime(start), FormatTime(now))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []CloneLane
	for rows.Next() {
		var l CloneLane
		var raw string
		if err := rows.Scan(&l.AccountID, &l.BrandID, &l.Platform, &l.RegionCode, &l.Language, &l.FormatSec, &raw, &l.Remaining); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(raw), &l.From); err != nil {
			return nil, err
		}
		if l.Remaining > 0 && len(l.From) > 0 {
			list = append(list, l)
		}
	}
	return list, rows.Err()
}

// An explicit pair, including a disabled rule, always owns that route. A replicated video
// cannot seed another implicit clone, even if its own metrics later qualify as a hit.
func (s *Store) CloneSource(ctx context.Context, pubID, targetBrandID string) (string, error) {
	return cloneSource(ctx, s.reader, pubID, targetBrandID)
}

func cloneSource(ctx context.Context, q studioReader, pubID, targetBrandID string) (string, error) {
	var code string
	err := q.QueryRowContext(ctx, `SELECT a.region_code FROM publications p
 JOIN platform_accounts a ON a.id=p.account_id JOIN region_policies r ON r.region_code=a.region_code
 JOIN brands b ON b.id=a.brand_id JOIN variants v ON v.id=p.variant_id
 WHERE p.id=?1 AND p.status='PUBLISHED' AND p.studio_visibility='public' AND b.status='ACTIVE' AND b.id!=?2
 AND a.account_status='ACTIVE' AND a.health_status='HEALTHY' AND r.enabled=1 AND v.geo_source_publication IS NULL
 AND NOT EXISTS(SELECT 1 FROM replication_rules rr WHERE rr.source_brand_id=b.id AND rr.target_brand_id=?2)
 AND NOT EXISTS(SELECT 1 FROM variant_replications vr WHERE vr.target_variant_id=v.id OR
 (vr.source_publication_id=p.id AND vr.target_brand_id=?2 AND vr.status='CREATED'))
 AND NOT EXISTS(SELECT 1 FROM variants other WHERE other.geo_source_publication=p.id AND other.brand_id=?2)`, pubID, targetBrandID).Scan(&code)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return code, err
}
