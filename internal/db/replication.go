package db

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"farms/internal/models"
)

// ReplicationRule defines auto-replication thresholds from one source brand to a target brand.
type ReplicationRule struct {
	ID            string `json:"id"`
	SourceBrandID string `json:"source_brand_id"`
	TargetBrandID string `json:"target_brand_id"`
	MinViews24h   int64  `json:"min_views_24h"`
	MinViews48h   int64  `json:"min_views_48h"`
	Enabled       bool   `json:"enabled"`
	CreatedAt     string `json:"created_at"`
	UpdatedAt     string `json:"updated_at"`
}

// VariantReplication records an idempotent hit clone from a public publication to a target brand.
type VariantReplication struct {
	ID                  string `json:"id"`
	SourcePublicationID string `json:"source_publication_id"`
	SourceVariantID     string `json:"source_variant_id"`
	TargetBrandID       string `json:"target_brand_id"`
	TargetVariantID     string `json:"target_variant_id"`
	TargetLanguage      string `json:"target_language"`
	Status              string `json:"status"`
	ErrorReason         string `json:"error_reason"`
	CreatedAt           string `json:"created_at"`
	UpdatedAt           string `json:"updated_at"`
}

// PublicHit describes a high-performing public topic publication eligible for cross-brand cloning.
type PublicHit struct {
	PublicationID string   `json:"publication_id"`
	VariantID     string   `json:"variant_id"`
	BrandID       string   `json:"brand_id"`
	BrandName     string   `json:"brand_name"`
	Language      string   `json:"language"`
	Platform      string   `json:"platform"`
	Handle        string   `json:"handle"`
	TopicID       string   `json:"topic_id"`
	AngleTitle    string   `json:"angle_title"`
	Views         int64    `json:"views"`
	AgeHours      int      `json:"age_hours"`
	PublishedAt   string   `json:"published_at"`
	ClonedBrands  []string `json:"cloned_brands"`
}

const replicationRuleCols = `id, source_brand_id, target_brand_id, min_views_24h, min_views_48h, enabled, created_at, updated_at`

func scanReplicationRule(r rowScanner) (ReplicationRule, error) {
	var out ReplicationRule
	err := r.Scan(&out.ID, &out.SourceBrandID, &out.TargetBrandID, &out.MinViews24h, &out.MinViews48h, &out.Enabled, &out.CreatedAt, &out.UpdatedAt)
	return out, err
}

// UpsertReplicationRule creates or updates a cross-brand hit replication rule.
func (s *Store) UpsertReplicationRule(ctx context.Context, rule ReplicationRule, now time.Time) (ReplicationRule, error) {
	rule.SourceBrandID = strings.TrimSpace(rule.SourceBrandID)
	rule.TargetBrandID = strings.TrimSpace(rule.TargetBrandID)
	if !models.IsValidSafeID(rule.SourceBrandID) || !models.IsValidSafeID(rule.TargetBrandID) {
		return ReplicationRule{}, errors.New("некоректний brand_id для правила реплікації")
	}
	if rule.SourceBrandID == rule.TargetBrandID {
		return ReplicationRule{}, errors.New("source_brand_id і target_brand_id мають бути різними")
	}
	if rule.MinViews24h < 0 || rule.MinViews48h < 0 {
		return ReplicationRule{}, errors.New("поріг переглядів не може бути від'ємним")
	}
	rule.ID = strings.TrimSpace(rule.ID)
	if rule.ID == "" {
		rule.ID = "rep_" + shortHashHex(rule.SourceBrandID+":"+rule.TargetBrandID, 10)
	} else if !models.IsValidSafeID(rule.ID) {
		return ReplicationRule{}, errors.New("некоректний rule id")
	}
	ts := FormatTime(now)
	var out ReplicationRule
	err := s.WithWriteTx(ctx, func(c *sql.Conn) error {
		var sErr error
		out, sErr = scanReplicationRule(c.QueryRowContext(ctx, `
INSERT INTO replication_rules(id, source_brand_id, target_brand_id, min_views_24h, min_views_48h, enabled, created_at, updated_at)
VALUES(?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(source_brand_id, target_brand_id) DO UPDATE SET
    min_views_24h = excluded.min_views_24h, min_views_48h = excluded.min_views_48h,
    enabled = excluded.enabled, updated_at = excluded.updated_at
RETURNING `+replicationRuleCols,
			rule.ID, rule.SourceBrandID, rule.TargetBrandID, rule.MinViews24h, rule.MinViews48h, rule.Enabled, ts, ts))
		return sErr
	})
	return out, err
}

// ListReplicationRules returns all configured brand replication rules.
func (s *Store) ListReplicationRules(ctx context.Context) ([]ReplicationRule, error) {
	rows, err := s.reader.QueryContext(ctx, `SELECT `+replicationRuleCols+` FROM replication_rules ORDER BY created_at ASC, id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ReplicationRule{}
	for rows.Next() {
		r, sErr := scanReplicationRule(rows)
		if sErr != nil {
			return nil, sErr
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// DeleteReplicationRule removes a replication rule by ID.
func (s *Store) DeleteReplicationRule(ctx context.Context, id string) error {
	if !models.IsValidSafeID(id) {
		return errors.New("некоректний rule id")
	}
	return s.WithWriteTx(ctx, func(c *sql.Conn) error {
		res, err := c.ExecContext(ctx, `DELETE FROM replication_rules WHERE id = ?`, id)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return sql.ErrNoRows
		}
		return nil
	})
}

// ListPublicHits returns public topic publications whose 24h, 72h, or latest views meet thresholds.
func (s *Store) ListPublicHits(ctx context.Context, minViews24h, minViews48h int64, limit int) ([]PublicHit, error) {
	if minViews24h < 0 {
		minViews24h = 0
	}
	if minViews48h < 0 {
		minViews48h = 0
	}
	rows, err := s.reader.QueryContext(ctx, `
WITH hits AS (
    SELECT p.id AS publication_id, v.id AS variant_id, b.id AS brand_id, b.name AS brand_name,
           v.language, p.platform, a.handle, src.external_id AS topic_id,
           COALESCE(NULLIF(ps.angle, ''), (SELECT ta.angle_title FROM topic_angles ta WHERE ta.variant_id = v.id ORDER BY ta.used_at DESC LIMIT 1), '') AS angle_title,
           COALESCE(lm.views, c72m.views, c24m.views, 0) AS views,
           CASE
               WHEN lm.collected_at IS NOT NULL THEN MAX(0, CAST((unixepoch(lm.collected_at) - unixepoch(p.published_at)) / 3600 AS INTEGER))
               WHEN c72m.views IS NOT NULL THEN 72
               ELSE 24
           END AS age_hours,
           p.published_at,
           c24m.views AS v24,
           c72m.views AS v72,
           lm.views AS v_latest,
           CASE WHEN lm.collected_at IS NOT NULL THEN MAX(0, CAST((unixepoch(lm.collected_at) - unixepoch(p.published_at)) / 3600 AS INTEGER)) ELSE -1 END AS latest_age_h
    FROM publications p
    JOIN variants v ON v.id = p.variant_id
    JOIN source_clips sc ON sc.id = v.clip_id
    JOIN sources src ON src.id = sc.source_id
    JOIN brands b ON b.id = v.brand_id
    JOIN platform_accounts a ON a.id = p.account_id
    LEFT JOIN publication_snapshot ps ON ps.publication_id = p.id
    LEFT JOIN cohort_samples c24 ON c24.publication_id = p.id AND c24.hours = 24
    LEFT JOIN publication_metrics c24m ON c24m.id = c24.metric_id
    LEFT JOIN cohort_samples c72 ON c72.publication_id = p.id AND c72.hours = 72
    LEFT JOIN publication_metrics c72m ON c72m.id = c72.metric_id
    LEFT JOIN publication_metrics lm ON lm.id = (
        SELECT pm.id FROM publication_metrics pm
        WHERE pm.publication_id = p.id AND pm.views IS NOT NULL
        ORDER BY pm.collected_at DESC, pm.id DESC LIMIT 1
    )
    WHERE p.status = 'PUBLISHED' AND p.studio_visibility = 'public' AND p.published_at IS NOT NULL
      AND src.origin_platform = 'topic' AND v.recipe_id = 'topic_autopilot'
)
SELECT publication_id, variant_id, brand_id, brand_name, language, platform, handle, topic_id, angle_title, views, age_hours, published_at
FROM hits
WHERE (v24 IS NOT NULL AND v24 >= ?1)
   OR (v72 IS NOT NULL AND v72 >= ?2)
   OR (v_latest IS NOT NULL AND (
       (latest_age_h >= 48 AND v_latest >= ?2)
       OR (latest_age_h BETWEEN 24 AND 47 AND v_latest >= ?1)
   ))
ORDER BY views DESC, published_at DESC, publication_id ASC
LIMIT ?3`, minViews24h, minViews48h, clampLimit(limit))
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []PublicHit{}
	idxByPub := map[string]int{}
	for rows.Next() {
		var h PublicHit
		if err := rows.Scan(&h.PublicationID, &h.VariantID, &h.BrandID, &h.BrandName, &h.Language, &h.Platform,
			&h.Handle, &h.TopicID, &h.AngleTitle, &h.Views, &h.AgeHours, &h.PublishedAt); err != nil {
			return nil, err
		}
		h.ClonedBrands = []string{}
		idxByPub[h.PublicationID] = len(out)
		out = append(out, h)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return out, nil
	}

	cRows, err := s.reader.QueryContext(ctx, `
SELECT source_publication_id, target_brand_id
FROM variant_replications
WHERE status = 'CREATED'
ORDER BY created_at ASC, target_brand_id ASC`)
	if err != nil {
		return nil, err
	}
	defer cRows.Close()
	for cRows.Next() {
		var pubID, targetBrand string
		if err := cRows.Scan(&pubID, &targetBrand); err != nil {
			return nil, err
		}
		if idx, ok := idxByPub[pubID]; ok {
			out[idx].ClonedBrands = append(out[idx].ClonedBrands, targetBrand)
		}
	}
	return out, cRows.Err()
}

const variantReplicationCols = `id, source_publication_id, source_variant_id, target_brand_id, COALESCE(target_variant_id, ''),
       target_language, status, error_reason, created_at, updated_at`

func scanVariantReplication(r rowScanner) (VariantReplication, error) {
	var v VariantReplication
	err := r.Scan(&v.ID, &v.SourcePublicationID, &v.SourceVariantID, &v.TargetBrandID, &v.TargetVariantID,
		&v.TargetLanguage, &v.Status, &v.ErrorReason, &v.CreatedAt, &v.UpdatedAt)
	return v, err
}

// GetReplicationBySourceAndTarget returns an existing replication record for (sourcePubID, targetBrandID).
func (s *Store) GetReplicationBySourceAndTarget(ctx context.Context, sourcePubID, targetBrandID string) (VariantReplication, error) {
	return scanVariantReplication(s.reader.QueryRowContext(ctx,
		`SELECT `+variantReplicationCols+` FROM variant_replications WHERE source_publication_id = ? AND target_brand_id = ?`,
		sourcePubID, targetBrandID))
}

// RecordReplication inserts or updates a replication attempt keyed by (source_publication_id, target_brand_id).
func (s *Store) RecordReplication(ctx context.Context, rep VariantReplication, now time.Time) (VariantReplication, error) {
	if err := normalizeReplication(&rep); err != nil {
		return VariantReplication{}, err
	}
	var out VariantReplication
	err := s.WithWriteTx(ctx, func(c *sql.Conn) error {
		var err error
		out, err = upsertReplication(ctx, c, rep, FormatTime(now))
		return err
	})
	return out, err
}

func normalizeReplication(rep *VariantReplication) error {
	rep.SourcePublicationID = strings.TrimSpace(rep.SourcePublicationID)
	rep.SourceVariantID = strings.TrimSpace(rep.SourceVariantID)
	rep.TargetBrandID = strings.TrimSpace(rep.TargetBrandID)
	rep.TargetVariantID = strings.TrimSpace(rep.TargetVariantID)
	rep.TargetLanguage = strings.TrimSpace(rep.TargetLanguage)
	rep.Status = strings.TrimSpace(rep.Status)
	rep.ErrorReason = strings.TrimSpace(rep.ErrorReason)
	if !models.IsValidSafeID(rep.SourcePublicationID) || !models.IsValidSafeID(rep.SourceVariantID) || !models.IsValidSafeID(rep.TargetBrandID) {
		return errors.New("некоректні ID для variant_replications")
	}
	if rep.TargetVariantID != "" && !models.IsValidSafeID(rep.TargetVariantID) {
		return errors.New("некоректний target_variant_id")
	}
	if rep.TargetLanguage == "" {
		return errors.New("target_language обов'язковий")
	}
	if rep.Status == "" {
		rep.Status = "PENDING"
	}
	if rep.Status != "PENDING" && rep.Status != "CREATED" && rep.Status != "FAILED" {
		return errors.New("некоректний статус реплікації")
	}
	rep.ID = strings.TrimSpace(rep.ID)
	if rep.ID == "" {
		rep.ID = "vrep_" + shortHashHex(rep.SourcePublicationID+":"+rep.TargetBrandID, 10)
	} else if !models.IsValidSafeID(rep.ID) {
		return errors.New("некоректний replication id")
	}
	return nil
}

// upsertReplication writes the record inside the caller's transaction. A CREATED record is never
// overwritten: a later failure or a competing retry gets the winning record back.
func upsertReplication(ctx context.Context, c *sql.Conn, rep VariantReplication, ts string) (VariantReplication, error) {
	out, err := scanVariantReplication(c.QueryRowContext(ctx, `
INSERT INTO variant_replications(
    id, source_publication_id, source_variant_id, target_brand_id, target_variant_id,
    target_language, status, error_reason, created_at, updated_at
) VALUES(?, ?, ?, ?, NULLIF(?, ''), ?, ?, ?, ?, ?)
ON CONFLICT(source_publication_id, target_brand_id) DO UPDATE SET
    target_variant_id = excluded.target_variant_id,
    target_language = excluded.target_language,
    status = excluded.status,
    error_reason = excluded.error_reason,
    updated_at = excluded.updated_at
WHERE variant_replications.status!='CREATED'
RETURNING `+variantReplicationCols,
		rep.ID, rep.SourcePublicationID, rep.SourceVariantID, rep.TargetBrandID, rep.TargetVariantID,
		rep.TargetLanguage, rep.Status, rep.ErrorReason, ts, ts))
	if errors.Is(err, sql.ErrNoRows) {
		out, err = scanVariantReplication(c.QueryRowContext(ctx, `SELECT `+variantReplicationCols+` FROM variant_replications WHERE source_publication_id=? AND target_brand_id=?`, rep.SourcePublicationID, rep.TargetBrandID))
	}
	return out, err
}

// ErrReplicaTaken means another pass already created this clone; the new variant is rolled back.
var ErrReplicaTaken = errors.New("клон уже створено іншим проходом")

// recordReplica marks a clone CREATED in the transaction that inserts its variant, so a crash
// between the two can never leave an untracked clone that the next pass would duplicate.
func recordReplica(ctx context.Context, c *sql.Conn, rep *VariantReplication, variantID, ts string) error {
	if rep == nil {
		return nil
	}
	rep.TargetVariantID, rep.Status = variantID, "CREATED"
	if err := normalizeReplication(rep); err != nil {
		return err
	}
	out, err := upsertReplication(ctx, c, *rep, ts)
	if err != nil {
		return err
	}
	if out.TargetVariantID != variantID {
		return ErrReplicaTaken
	}
	*rep = out
	return nil
}

// ListReplications returns recent variant replication records.
func (s *Store) ListReplications(ctx context.Context, limit int) ([]VariantReplication, error) {
	rows, err := s.reader.QueryContext(ctx,
		`SELECT `+variantReplicationCols+` FROM variant_replications ORDER BY updated_at DESC, id ASC LIMIT ?`,
		clampLimit(limit))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []VariantReplication{}
	for rows.Next() {
		r, sErr := scanVariantReplication(rows)
		if sErr != nil {
			return nil, sErr
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
