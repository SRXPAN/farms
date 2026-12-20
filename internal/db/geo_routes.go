package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"farms/internal/monetize"
)

// A nil account list preserves legacy fanout. For a routed video the destination list is
// snapshotted with its storyboard. Never reuse the same render for incompatible channels.
type GeoRoute struct {
	Platform            string
	Preset              string
	Accounts            []string
	SourcePublicationID string // implicit ROI clones only
}

var ErrGeoPaused = errors.New("регіони бренду на паузі")

func GeoPreset(sec int) string {
	if sec == 70 {
		return monetize.Rewards70
	}
	return monetize.Short40
}

type formatGroup struct {
	route  GeoRoute
	weight int
	used   int
}

// GeoRouteFor selects one format per requested render, weighted by the daily room of the
// busiest channel sharing it. A topic override wins over defaults, never over a channel lock.
func (s *Store) GeoRouteFor(ctx context.Context, brandID, topicID, preferPlatform string, now time.Time) (GeoRoute, error) {
	var topicPreset string
	err := s.reader.QueryRowContext(ctx, `SELECT coalesce((SELECT target_duration_preset FROM topics WHERE id=? AND brand_id=?),'')`,
		topicID, brandID).Scan(&topicPreset)
	if err != nil {
		return GeoRoute{}, err
	}
	rows, err := s.reader.QueryContext(ctx, `SELECT a.id,a.platform,a.max_posts_per_day,
 coalesce(a.lock_format_sec,a.format_sec,0), a.lock_format_sec IS NOT NULL OR a.allocation_mode='manual',
 coalesce(r.enabled,1)
 FROM platform_accounts a LEFT JOIN region_policies r ON r.region_code=a.region_code
 WHERE a.brand_id=? AND a.account_status IN ('ACTIVE','WARMING_UP') ORDER BY a.platform,a.id`, brandID)
	if err != nil {
		return GeoRoute{}, err
	}
	defer rows.Close()
	groups := map[string]*formatGroup{}
	var other []string
	var paused bool
	for rows.Next() {
		var id, platform string
		var limit, sec int
		var locked, enabled bool
		if err := rows.Scan(&id, &platform, &limit, &sec, &locked, &enabled); err != nil {
			return GeoRoute{}, err
		}
		if !enabled {
			paused = true
			continue
		}
		if sec == 0 {
			other = append(other, id)
			continue
		}
		preset := GeoPreset(sec)
		if !locked && topicPreset != "" {
			preset = topicPreset
		}
		g := groups[preset]
		if g == nil {
			g = &formatGroup{route: GeoRoute{Platform: platform, Preset: preset}}
			groups[preset] = g
		}
		if platform == preferPlatform {
			g.route.Platform = platform
		}
		g.route.Accounts = append(g.route.Accounts, id)
		g.weight = max(g.weight, limit)
	}
	if err := rows.Err(); err != nil {
		return GeoRoute{}, err
	}
	if len(groups) == 0 {
		if !paused {
			return GeoRoute{}, nil
		}
		if len(other) > 0 {
			return GeoRoute{Accounts: other}, nil
		}
		return GeoRoute{}, ErrGeoPaused
	}
	var pick *formatGroup
	for _, key := range []string{monetize.Short40, monetize.Rewards70} {
		g := groups[key]
		if g == nil {
			continue
		}
		if preferPlatform != "" && g.route.Platform == preferPlatform {
			pick = g
			break
		}
		if len(groups) > 1 {
			err := s.reader.QueryRowContext(ctx, `SELECT count(*) FROM variants WHERE brand_id=? AND duration_preset=?
 AND geo_targets IS NOT NULL AND created_at>=? AND status NOT IN ('FAILED','QUARANTINE')`,
				brandID, key, FormatTime(now.AddDate(0, 0, -7))).Scan(&g.used)
			if err != nil {
				return GeoRoute{}, err
			}
		}
		if pick == nil || g.used*pick.weight < pick.used*g.weight ||
			(g.used*pick.weight == pick.used*g.weight && g.weight > pick.weight) {
			pick = g
		}
	}
	pick.route.Accounts = append(pick.route.Accounts, other...)
	return pick.route, nil
}

func saveGeoRoute(ctx context.Context, c *sql.Conn, v Variant, b Storyboard, now time.Time) error {
	g := b.Route
	if len(g.Accounts) == 0 && g.SourcePublicationID == "" {
		return nil
	}
	if g.Preset != "" && b.Preset != g.Preset {
		return errors.New("формат сценарію не відповідає каналу")
	}
	if g.SourcePublicationID != "" {
		if err := checkCloneSlot(ctx, c, g, v.BrandID, now); err != nil {
			return err
		}
	}
	data, err := json.Marshal(g.Accounts)
	if err != nil {
		return err
	}
	_, err = c.ExecContext(ctx, `UPDATE variants SET geo_targets=?,geo_source_publication=nullif(?,'') WHERE id=?`,
		string(data), g.SourcePublicationID, v.ID)
	return err
}

// Account IDs are never accepted from an HTTP publication request. Recheck pauses and any
// operator lock set after rendering, even if a stale worker already chose the destination.
const geoCurrent = `(pa.region_code IS NULL OR EXISTS (SELECT 1 FROM region_policies rp
 WHERE rp.region_code=pa.region_code AND rp.enabled=1))
 AND (v.recipe_id!='topic_autopilot' OR pa.region_code IS NULL
 OR (pa.lock_format_sec IS NULL AND pa.allocation_mode='auto')
 OR coalesce(pa.lock_format_sec,pa.format_sec)=CASE v.duration_preset WHEN 'rewards_70s' THEN 70 ELSE 40 END)`

const geoEligible = geoCurrent + ` AND (v.geo_targets IS NULL OR pa.id IN (SELECT value FROM json_each(v.geo_targets)))`

// A queued post can outlive a policy change. Check again in the claim transaction.
// A deliberate account replacement retains the slot, subject to the new account's locks.
const geoQueued = `EXISTS(SELECT 1 FROM platform_accounts pa JOIN variants v ON v.id=p.variant_id
 WHERE pa.id=p.account_id AND ` + geoCurrent + `)`

func (s *Store) GeoDestinations(ctx context.Context, variantID string) ([]string, error) {
	rows, err := s.reader.QueryContext(ctx, `SELECT pa.id FROM variants v JOIN platform_accounts pa ON pa.brand_id=v.brand_id
 WHERE v.id=? AND `+geoEligible, variantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		list = append(list, id)
	}
	return list, rows.Err()
}

func (s *Store) ReplicationAllowed(ctx context.Context, sourcePubID, targetBrandID string) (bool, error) {
	// Explicit user rules still work outside the four managed markets. A paused
	// destination with no unpaused channels may not be selected implicitly.
	var allowed bool
	err := s.reader.QueryRowContext(ctx, `SELECT
 NOT EXISTS(SELECT 1 FROM publications p JOIN platform_accounts a ON p.account_id=a.id JOIN region_policies r
 ON r.region_code=a.region_code WHERE p.id=?1 AND r.enabled=0)
 AND (NOT EXISTS(SELECT 1 FROM platform_accounts WHERE brand_id=?2 AND region_code IS NOT NULL)
 OR EXISTS(SELECT 1 FROM platform_accounts a JOIN region_policies r ON a.region_code=r.region_code
 WHERE a.brand_id=?2 AND r.enabled=1 AND a.account_status IN ('ACTIVE','WARMING_UP')))`,
		sourcePubID, targetBrandID).Scan(&allowed)
	return allowed, err
}

func checkCloneSlot(ctx context.Context, c *sql.Conn, g GeoRoute, brandID string, now time.Time) error {
	if len(g.Accounts) != 1 {
		return errors.New("потрібен один канал реплікації")
	}
	lanes, err := cloneLanes(ctx, c, now)
	if err != nil {
		return err
	}
	code, err := cloneSource(ctx, c, g.SourcePublicationID, brandID)
	if err != nil {
		return err
	}
	for _, l := range lanes {
		if l.AccountID == g.Accounts[0] && brandID == l.BrandID && g.Preset == GeoPreset(l.FormatSec) && slices.Contains(l.From, code) {
			return nil
		}
	}
	return errors.New("ліміт реплікацій вичерпано або політику змінено")
}
