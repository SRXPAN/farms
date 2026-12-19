package db

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"
)

// SaveReplicationRule is the operator's way to create or replace a rule (Workbench and CLI).
// Every clone costs an LLM call and a render, so a zero threshold, which would clone every
// public video, is refused here, and both brands must exist.
func (s *Store) SaveReplicationRule(ctx context.Context, rule ReplicationRule, now time.Time) (ReplicationRule, error) {
	if rule.MinViews24h < 1 || rule.MinViews48h < 1 {
		return ReplicationRule{}, errors.New("поріг переглядів має бути від 1")
	}
	brands, err := s.ListBrands(ctx)
	if err != nil {
		return ReplicationRule{}, err
	}
	for _, id := range []string{rule.SourceBrandID, rule.TargetBrandID} {
		if !slices.ContainsFunc(brands, func(b Brand) bool { return b.ID == strings.TrimSpace(id) }) {
			return ReplicationRule{}, errors.New("бренд не знайдено")
		}
	}
	rule.ID = "" // derived from the pair, so saving twice edits the same rule
	return s.UpsertReplicationRule(ctx, rule, now)
}
