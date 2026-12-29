package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"maps"
	"slices"
	"time"
)

// A nil scope means a manual source. An empty non-nil scope means no active
// subscriber remains. Never fall back to language-wide fanout after pause/delete.
type Subscriptions map[string]map[string]bool

func (s *Store) Subscriptions(ctx context.Context) (Subscriptions, error) {
	rows, err := s.reader.QueryContext(ctx, `SELECT s.id,a.brand_id FROM sources s LEFT JOIN subscribed_sources a ON a.source_id=s.id WHERE s.channel_scoped=1`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := Subscriptions{}
	for rows.Next() {
		var src string
		var brand sql.NullString
		if err := rows.Scan(&src, &brand); err != nil {
			return nil, err
		}
		if result[src] == nil {
			result[src] = map[string]bool{}
		}
		if brand.Valid {
			result[src][brand.String] = true
		}
	}
	return result, rows.Err()
}

// SubscribedWork lists the donor videos the autopilot may process now. New videos of a brand that turned
// automatic processing off wait for the operator.
func (s *Store) SubscribedWork(ctx context.Context, now time.Time) (map[string]bool, error) {
	return s.idSet(ctx, `SELECT DISTINCT s.id FROM sources s JOIN subscribed_sources a ON a.source_id=s.id
 LEFT JOIN source_settings ss ON ss.brand_id=a.brand_id
 WHERE s.channel_scoped=1 AND (s.status<>'PENDING' OR coalesce(ss.auto_process_new,1)=1) AND (s.next_retry_at IS NULL OR s.next_retry_at<=?) AND (
 s.status IN ('PENDING','TRIAGED') OR (s.status='CLIPPED' AND (
 NOT EXISTS(SELECT 1 FROM source_clips c JOIN variants v ON v.clip_id=c.id WHERE c.source_id=s.id AND v.brand_id=a.brand_id)
 OR EXISTS(SELECT 1 FROM source_clips c JOIN variants v ON v.clip_id=c.id WHERE c.source_id=s.id AND v.brand_id=a.brand_id
 AND (c.status='PENDING' OR v.status IN ('PENDING','MUTATED','RENDERED') OR (v.status='READY' AND EXISTS(
 SELECT 1 FROM platform_accounts p WHERE p.brand_id=v.brand_id AND p.account_status='ACTIVE'
 AND NOT EXISTS(SELECT 1 FROM publications pub WHERE pub.variant_id=v.id AND pub.platform=p.platform AND pub.status!='SUPERSEDED'))))))))`, FormatTime(now))
}

// VariantsOfSources lists the unfinished videos made of the given donor videos.
func (s *Store) VariantsOfSources(ctx context.Context, sources map[string]bool) (map[string]bool, error) {
	ids, err := json.Marshal(slices.Collect(maps.Keys(sources)))
	if err != nil {
		return nil, err
	}
	return s.idSet(ctx, `SELECT v.id FROM source_clips c JOIN variants v ON v.clip_id=c.id
 WHERE c.source_id IN (SELECT value FROM json_each(?)) AND v.status IN ('PENDING','MUTATED','RENDERED','READY')`, string(ids))
}

// SourceOf names the donor video of a source or of one of its clips.
func (s *Store) SourceOf(ctx context.Context, entity, id string) (source string, err error) {
	if entity == "source" {
		return id, nil
	}
	err = s.reader.QueryRowContext(ctx, "SELECT source_id FROM source_clips WHERE id=?", id).Scan(&source)
	return source, err
}

func (s *Store) SubscribedVariants(ctx context.Context) (map[string]bool, error) {
	return s.idSet(ctx, `SELECT v.id FROM subscribed_sources a JOIN source_clips c ON c.source_id=a.source_id
 JOIN variants v ON v.clip_id=c.id AND v.brand_id=a.brand_id WHERE v.status IN ('PENDING','MUTATED','RENDERED','READY')`)
}
