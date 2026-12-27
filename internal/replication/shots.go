package replication

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"farms/internal/db"
)

func (s *Service) loadCleanSourceShots(ctx context.Context, variantID string, sb storyboard) (db.Topic, []db.TopicShot, error) {
	srcTopic, err := s.Store.GetTopic(ctx, sb.TopicID)
	if err != nil {
		return db.Topic{}, nil, err
	}
	allShots, err := s.Store.EditorialShots(ctx, srcTopic.ID, variantID)
	if err != nil {
		return db.Topic{}, nil, err
	}
	byID := make(map[string]db.TopicShot, len(allShots))
	for _, sh := range allShots {
		byID[sh.ID] = sh
	}
	unique := make([]db.TopicShot, 0, len(sb.ShotIDs))
	seen := make(map[string]bool, len(sb.ShotIDs))
	for _, id := range sb.ShotIDs {
		if id == "" {
			continue
		}
		sh, ok := byID[id]
		if !ok {
			return db.Topic{}, nil, fmt.Errorf("шот джерела %s не знайдено", id)
		}
		if sh.IsClean == nil || !*sh.IsClean {
			return db.Topic{}, nil, fmt.Errorf("шот джерела %s не є чистим", id)
		}
		if info, statErr := os.Stat(sh.FilePath); statErr != nil || info.IsDir() {
			return db.Topic{}, nil, fmt.Errorf("файл шоту %s відсутній на диску: %w", sh.FilePath, statErr)
		}
		if !seen[id] {
			seen[id] = true
			unique = append(unique, sh)
		}
	}
	for _, id := range sb.spares() {
		sh, ok := byID[id]
		if info, err := os.Stat(sh.FilePath); ok && !seen[id] && err == nil && !info.IsDir() {
			seen[id] = true
			unique = append(unique, sh)
		}
	}
	return srcTopic, unique, nil
}

func (s *Service) ensureTargetTopicAndShots(ctx context.Context, brand db.Brand, srcTopic db.Topic, srcShots []db.TopicShot, now time.Time) (db.Topic, map[string]string, error) {
	tgtTopic, found, err := s.findBrandTopic(ctx, brand.ID, srcTopic.Query)
	if err != nil {
		return db.Topic{}, nil, err
	}
	if !found {
		tgtTopic, err = s.Store.CreateTopic(ctx, brand.ID, srcTopic.Query, srcTopic.SearchModifiers, now)
		if err != nil {
			if retry, ok, lErr := s.findBrandTopic(ctx, brand.ID, srcTopic.Query); lErr == nil && ok {
				tgtTopic = retry
			} else {
				return db.Topic{}, nil, err
			}
		}
	}
	if !strings.EqualFold(tgtTopic.Language, brand.Language) {
		return db.Topic{}, nil, fmt.Errorf("мова цільової теми %s не збігається з мовою бренду %s", tgtTopic.Language, brand.Language)
	}
	if !tgtTopic.ShareFootage {
		if err := s.Store.SetAutoTopic(ctx, tgtTopic.ID, tgtTopic.AutopilotEnabled, max(1, tgtTopic.PostsPerDay), max(1, tgtTopic.MinCleanShots), true); err != nil {
			return db.Topic{}, nil, err
		}
		tgtTopic.ShareFootage = true
	}

	toInsert := make([]db.TopicShot, len(srcShots))
	for i, sh := range srcShots {
		// Omit DHash/PHash when intentionally sharing clean shots cross-brand so InsertTopicShots does not skip them.
		toInsert[i] = db.TopicShot{
			SharedFrom: sh.ID, SourceURL: sh.SourceURL, SourceTitle: sh.SourceTitle,
			FilePath: sh.FilePath, ThumbPath: sh.ThumbPath, DurationMs: sh.DurationMs,
		}
	}
	inserted, err := s.Store.InsertTopicShots(ctx, tgtTopic.ID, toInsert, now)
	if err != nil {
		return db.Topic{}, nil, err
	}
	if len(inserted) != len(srcShots) {
		return db.Topic{}, nil, fmt.Errorf("клоновано %d з %d шотів", len(inserted), len(srcShots))
	}
	verdicts := make([]db.ShotVerdict, len(inserted))
	shotMap := make(map[string]string, len(srcShots))
	for i, cl := range inserted {
		verdicts[i] = db.ShotVerdict{ShotID: cl.ID, Tags: srcShots[i].VisualTags, IsClean: true, Look: srcShots[i].Look}
		shotMap[srcShots[i].ID] = cl.ID
	}
	if err := s.Store.ApplyShotVerdicts(ctx, verdicts); err != nil {
		return db.Topic{}, nil, err
	}
	return tgtTopic, shotMap, nil
}

func (s *Service) findBrandTopic(ctx context.Context, brandID, query string) (db.Topic, bool, error) {
	topics, err := s.Store.ListTopics(ctx)
	if err != nil {
		return db.Topic{}, false, err
	}
	want := strings.TrimSpace(query)
	for _, t := range topics {
		if t.BrandID == brandID && strings.EqualFold(strings.TrimSpace(t.Query), want) {
			return t, true, nil
		}
	}
	return db.Topic{}, false, nil
}
