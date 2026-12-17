// Package replication clones high-performing public topic videos across brands and languages.
package replication

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"farms/internal/db"
	"farms/internal/llm"
	"farms/internal/models"
	"farms/internal/sanity"
)

// Service orchestrates cross-brand viral hit replication.
type Service struct {
	Root   string
	Store  *db.Store
	LLM    *llm.Client
	Sanity *sanity.Gate
	Now    func() time.Time
}

// CloneResult summarizes a single cross-brand replication outcome.
type CloneResult struct {
	ReplicationID   string `json:"replication_id"`
	SourcePubID     string `json:"source_publication_id"`
	TargetBrandID   string `json:"target_brand_id"`
	TargetTopicID   string `json:"target_topic_id"`
	TargetVariantID string `json:"target_variant_id"`
	Reused          bool   `json:"reused"`
}

type storyScene struct {
	Narration string `json:"narration"`
	Shot      int    `json:"shot"`
	Mood      string `json:"mood"`
}

type storyboard struct {
	ScriptModel string       `json:"script_model,omitempty"`
	AngleTitle  string       `json:"angle_title"`
	HookSummary string       `json:"hook_summary"`
	HookText    string       `json:"hook_text"`
	CaptionText string       `json:"caption_text"`
	Hashtags    []string     `json:"hashtags"`
	Scenes      []storyScene `json:"scenes"`
	ShotIDs     []string     `json:"shot_ids,omitempty"`
	TopicID     string       `json:"topic_id,omitempty"`
}

// ClonePublication idempotently translates and clones a public viral topic publication into targetBrandID.
func (s *Service) ClonePublication(ctx context.Context, sourcePubID, targetBrandID string) (CloneResult, error) {
	if s == nil || s.Store == nil || s.LLM == nil {
		return CloneResult{}, errors.New("сервіс реплікації не ініціалізовано")
	}
	if !models.IsValidSafeID(sourcePubID) || !models.IsValidSafeID(targetBrandID) {
		return CloneResult{}, errors.New("некоректний source_publication_id або target_brand_id")
	}
	if existing, err := s.Store.GetReplicationBySourceAndTarget(ctx, sourcePubID, targetBrandID); err == nil &&
		existing.Status == "CREATED" && existing.TargetVariantID != "" {
		res := CloneResult{
			ReplicationID: existing.ID, SourcePubID: sourcePubID,
			TargetBrandID: targetBrandID, TargetVariantID: existing.TargetVariantID, Reused: true,
		}
		if vv, vErr := s.Store.GetVariantView(ctx, existing.TargetVariantID); vErr == nil {
			res.TargetTopicID = strings.TrimPrefix(vv.SourceID, "src_")
		}
		return res, nil
	}

	now := s.now()
	srcVar, srcSB, err := s.readSourcePub(ctx, sourcePubID)
	if err != nil {
		return CloneResult{}, err
	}
	targetBrand, err := s.Store.GetBrandByID(ctx, targetBrandID)
	if err != nil {
		return CloneResult{}, fmt.Errorf("цільовий бренд %q не знайдено: %w", targetBrandID, err)
	}
	if targetBrand.Status != "ACTIVE" {
		return CloneResult{}, fmt.Errorf("цільовий бренд %q неактивний (%s)", targetBrandID, targetBrand.Status)
	}
	if targetBrand.ID == srcVar.BrandID {
		return CloneResult{}, errors.New("цільовий бренд має відрізнятися від бренду джерела")
	}

	fail := func(cause error) (CloneResult, error) {
		if targetBrand.Language != "" && srcVar.ID != "" {
			_, _ = s.Store.RecordReplication(ctx, db.VariantReplication{
				SourcePublicationID: sourcePubID, SourceVariantID: srcVar.ID,
				TargetBrandID: targetBrandID, TargetLanguage: targetBrand.Language,
				Status: "FAILED", ErrorReason: cause.Error(),
			}, now)
		}
		return CloneResult{}, cause
	}

	gate, err := s.sanityGate()
	if err != nil {
		return fail(err)
	}
	if !gate.Supports(targetBrand.Language) {
		return fail(fmt.Errorf("мова %s не підтримується Content Sanity Gate", targetBrand.Language))
	}

	srcTopic, srcShots, err := s.loadCleanSourceShots(ctx, srcSB)
	if err != nil {
		return fail(err)
	}
	tgtTopic, shotMap, err := s.ensureTargetTopicAndShots(ctx, targetBrand, srcTopic, srcShots, now)
	if err != nil {
		return fail(err)
	}

	cta, ctaRule, ctaText, preset, err := s.planTarget(ctx, targetBrand, tgtTopic)
	if err != nil {
		return fail(err)
	}
	translated, model, err := s.translateStoryboard(ctx, gate, srcVar.Language, targetBrand, tgtTopic, srcSB, cta.Applied, ctaRule, ctaText)
	if err != nil {
		return fail(err)
	}

	translated.TopicID = tgtTopic.ID
	translated.ScriptModel = model
	translated.ShotIDs = make([]string, len(srcSB.ShotIDs))
	for i, srcShotID := range srcSB.ShotIDs {
		translated.ShotIDs[i] = shotMap[srcShotID]
	}
	rawScript, _ := json.Marshal(translated)
	targetVar, err := s.Store.CreateStoryboard(ctx, tgtTopic, db.Storyboard{
		VoiceID: targetBrand.VoiceID, Script: string(rawScript), Preset: preset.ID,
		CTA: cta, AngleTitle: translated.AngleTitle, HookSummary: translated.HookSummary, ShotIDs: translated.ShotIDs,
	}, now)
	if err != nil {
		return fail(err)
	}

	rep, err := s.Store.RecordReplication(ctx, db.VariantReplication{
		SourcePublicationID: sourcePubID, SourceVariantID: srcVar.ID, TargetBrandID: targetBrandID,
		TargetVariantID: targetVar.ID, TargetLanguage: targetBrand.Language, Status: "CREATED",
	}, now)
	if err != nil {
		return fail(err)
	}
	return CloneResult{
		ReplicationID: rep.ID, SourcePubID: sourcePubID, TargetBrandID: targetBrandID,
		TargetTopicID: tgtTopic.ID, TargetVariantID: targetVar.ID,
	}, nil
}

// RunAuto evaluates enabled replication rules against public hits and clones up to maxPerPass items.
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
	for _, rule := range rules {
		if !rule.Enabled {
			continue
		}
		hits, hErr := s.Store.ListPublicHits(ctx, rule.MinViews24h, rule.MinViews48h, 200)
		if hErr != nil {
			problems = append(problems, hErr)
			continue
		}
		for _, hit := range hits {
			if ctx.Err() != nil {
				return results, errors.Join(append(problems, ctx.Err())...)
			}
			if hit.BrandID != rule.SourceBrandID || slices.Contains(hit.ClonedBrands, rule.TargetBrandID) {
				continue
			}
			if existing, gErr := s.Store.GetReplicationBySourceAndTarget(ctx, hit.PublicationID, rule.TargetBrandID); gErr == nil &&
				existing.Status == "CREATED" && existing.TargetVariantID != "" {
				continue
			}
			res, cErr := s.ClonePublication(ctx, hit.PublicationID, rule.TargetBrandID)
			if cErr != nil {
				problems = append(problems, fmt.Errorf("%s->%s: %w", hit.PublicationID, rule.TargetBrandID, cErr))
				continue
			}
			results = append(results, res)
			if len(results) >= maxPerPass {
				return results, errors.Join(problems...)
			}
		}
	}
	return results, errors.Join(problems...)
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func (s *Service) sanityGate() (*sanity.Gate, error) {
	if s.Sanity != nil {
		return s.Sanity, nil
	}
	if strings.TrimSpace(s.Root) == "" {
		return nil, errors.New("sanity gate не налаштовано")
	}
	gate, err := sanity.LoadDir(filepath.Join(s.Root, "config"))
	if err != nil {
		return nil, err
	}
	s.Sanity = gate
	return gate, nil
}

func (s *Service) readSourcePub(ctx context.Context, pubID string) (db.VariantView, storyboard, error) {
	var varID, status, vis string
	err := s.Store.Reader().QueryRowContext(ctx,
		"SELECT variant_id, status, COALESCE(studio_visibility, '') FROM publications WHERE id = ?", pubID).
		Scan(&varID, &status, &vis)
	if errors.Is(err, sql.ErrNoRows) {
		return db.VariantView{}, storyboard{}, fmt.Errorf("публікацію %s не знайдено", pubID)
	}
	if err != nil {
		return db.VariantView{}, storyboard{}, err
	}
	if status != "PUBLISHED" || vis != "public" {
		return db.VariantView{}, storyboard{}, fmt.Errorf("реплікація дозволена лише для PUBLISHED public (статус=%s, видимість=%s)", status, vis)
	}
	srcVar, err := s.Store.GetVariantView(ctx, varID)
	if err != nil {
		return db.VariantView{}, storyboard{}, err
	}
	var sb storyboard
	if err := json.Unmarshal([]byte(srcVar.ScriptJSON), &sb); err != nil {
		return db.VariantView{}, storyboard{}, fmt.Errorf("некоректний script_json джерела: %w", err)
	}
	if sb.TopicID == "" && strings.HasPrefix(srcVar.SourceID, "src_") {
		sb.TopicID = strings.TrimPrefix(srcVar.SourceID, "src_")
	}
	if sb.TopicID == "" || len(sb.Scenes) == 0 || len(sb.ShotIDs) != len(sb.Scenes) {
		return db.VariantView{}, storyboard{}, errors.New("сторіборд джерела не містить topic_id або відповідних scenes/shot_ids")
	}
	return srcVar, sb, nil
}
