package replication

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"farms/internal/db"
	"farms/internal/regions"
)

// RunAuto gives explicit brand pairs first choice, then uses the remaining budget
// for regional hits. CloneSource excludes every explicit pair, including disabled ones.
func (s *Service) RunAuto(ctx context.Context, maxPerPass int) ([]CloneResult, error) {
	if s == nil || s.Store == nil || s.LLM == nil {
		return nil, errors.New("сервіс реплікації не ініціалізовано")
	}
	if maxPerPass <= 0 {
		maxPerPass = 10
	}
	rules, err := s.Store.ListReplicationRules(ctx)
	if err != nil {
		return nil, err
	}
	var results []CloneResult
	var problems []error
	attempted := make(map[[2]string]bool)
	clone := func(hit db.PublicHit, target string, route db.GeoRoute) bool {
		pair := [2]string{hit.PublicationID, target}
		if attempted[pair] || slices.Contains(hit.ClonedBrands, target) {
			return false
		}
		attempted[pair] = true
		res, err := s.clonePublication(ctx, hit.PublicationID, target, route)
		if errors.Is(err, db.ErrGeoPaused) || res.Reused {
			return false
		}
		if err != nil {
			problems = append(problems, fmt.Errorf("%s->%s: %w", hit.PublicationID, target, err))
			return false
		}
		results = append(results, res)
		return true
	}
	for _, rule := range rules {
		if !rule.Enabled {
			continue
		}
		hits, err := s.Store.ListPublicHits(ctx, rule.MinViews24h, rule.MinViews48h, 200)
		if err != nil {
			problems = append(problems, err)
			continue
		}
		for _, hit := range hits {
			if ctx.Err() != nil {
				return results, errors.Join(append(problems, ctx.Err())...)
			}
			if hit.BrandID != rule.SourceBrandID || slices.Contains(hit.ClonedBrands, rule.TargetBrandID) {
				continue
			}
			// A reverse rule must not send an earlier translation back to its source.
			var derived bool
			err := s.Store.Reader().QueryRowContext(ctx, `SELECT geo_source_publication IS NOT NULL OR EXISTS(
 SELECT 1 FROM variant_replications WHERE target_variant_id=variants.id) FROM variants WHERE id=?`, hit.VariantID).Scan(&derived)
			if err != nil {
				problems = append(problems, err)
				continue
			}
			if !derived && clone(hit, rule.TargetBrandID, db.GeoRoute{}) && len(results) >= maxPerPass {
				return results, errors.Join(problems...)
			}
		}
	}
	lanes, err := s.Store.CloneLanesForMode(ctx, s.now(), s.AllocatorMode)
	if err != nil || len(lanes) == 0 {
		return results, errors.Join(append(problems, err)...)
	}
	hits, err := s.Store.ListPublicHits(ctx, 5000, 10000, 200)
	if err != nil {
		return results, errors.Join(append(problems, err)...)
	}
	for _, lane := range lanes {
		region, ok := regions.Lookup(lane.RegionCode)
		if !ok || region.Status != "active" || !strings.EqualFold(region.Locale, lane.Language) {
			continue
		}
		for _, hit := range hits {
			if ctx.Err() != nil {
				return results, errors.Join(append(problems, ctx.Err())...)
			}
			if hit.BrandID == lane.BrandID || slices.Contains(hit.ClonedBrands, lane.BrandID) {
				continue
			}
			code, err := s.Store.CloneSource(ctx, hit.PublicationID, lane.BrandID)
			if err != nil {
				problems = append(problems, err)
				continue
			}
			if code == "" || !slices.Contains(lane.From, code) {
				continue
			}
			route := db.GeoRoute{SourcePublicationID: hit.PublicationID, Accounts: []string{lane.AccountID},
				Platform: lane.Platform, Preset: db.GeoPreset(lane.FormatSec)}
			if clone(hit, lane.BrandID, route) {
				lane.Remaining--
				if len(results) >= maxPerPass {
					return results, errors.Join(problems...)
				}
				if lane.Remaining == 0 {
					break
				}
			}
		}
	}
	return results, errors.Join(problems...)
}
