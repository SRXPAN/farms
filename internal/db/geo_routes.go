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
	return s.GeoRouteIn(ctx, brandID, topicID, preferPlatform, "", now)
}

// ErrFormatLocked means that every channel of the brand is locked to another format.
var ErrFormatLocked = errors.New("усі канали бренду закріплені за іншим форматом")

// GeoRouteIn is GeoRouteFor with the format chosen for one video. Channels locked to another
// format are left out; an empty preset keeps the usual choice.
func (s *Store) GeoRouteIn(ctx context.Context, brandID, topicID, preferPlatform, ordered string, now time.Time) (GeoRoute, error) {
	var topicPreset string
	err := s.reader.QueryRowContext(ctx, `SELECT coalesce((SELECT target_duration_preset FROM topics WHERE id=? AND brand_id=?),'')`,
		topicID, brandID).Scan(&topicPreset)
	if err != nil {
		return GeoRoute{}, err
	}
	if ordered != "" {
		topicPreset = ordered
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
	if ordered != "" && len(groups) > 0 {
		if groups[ordered] == nil && len(other) == 0 {
			return GeoRoute{}, ErrFormatLocked
		}
		if groups[ordered] == nil {
			return GeoRoute{Accounts: other}, nil
		}
		groups = map[string]*formatGroup{ordered: groups[ordered]}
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

// The queue, the final claim and reassignment must honor the same target list,
// region switches and format locks, including changes made after a render.
const geoEligible = `EXISTS(SELECT 1 FROM eligible_variant_accounts e
 WHERE e.variant_id=v.id AND e.account_id=pa.id)`

const geoQueued = `EXISTS(SELECT 1 FROM eligible_variant_accounts e
 WHERE e.variant_id=p.variant_id AND e.account_id=p.account_id)`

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
