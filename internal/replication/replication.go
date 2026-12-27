// Package replication clones high-performing public topic videos across brands and languages.
package replication

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"strings"
	"time"

	"farms/internal/db"
	"farms/internal/llm"
	"farms/internal/models"
	"farms/internal/sanity"
	"farms/internal/staging"
)

// Service orchestrates cross-brand viral hit replication.
type Service struct {
	AllocatorMode string
	Root          string
	Store         *db.Store
	LLM           *llm.Client
	Sanity        *sanity.Gate
	Now           func() time.Time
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
	// The picture of a matched scene goes to the clone unchanged.
	Visual string          `json:"visual,omitempty"`
	Need   json.RawMessage `json:"need,omitempty"`
	Pick   scenePick       `json:"pick,omitempty"`
	Show   *staging.Show   `json:"show,omitempty"`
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
	return s.clonePublication(ctx, sourcePubID, targetBrandID, db.GeoRoute{})
}

func (s *Service) existingClone(ctx context.Context, sourcePubID, targetBrandID string) (CloneResult, error) {
	existing, err := s.Store.GetReplicationBySourceAndTarget(ctx, sourcePubID, targetBrandID)
	if errors.Is(err, sql.ErrNoRows) {
		return CloneResult{}, nil
	}
	if err != nil || existing.Status != "CREATED" || existing.TargetVariantID == "" {
		return CloneResult{}, err
	}
	res := CloneResult{
		ReplicationID: existing.ID, SourcePubID: sourcePubID,
		TargetBrandID: targetBrandID, TargetVariantID: existing.TargetVariantID, Reused: true,
	}
	if vv, vErr := s.Store.GetVariantView(ctx, existing.TargetVariantID); vErr == nil {
		res.TargetTopicID = strings.TrimPrefix(vv.SourceID, "src_")
	}
	return res, nil
}

func (s *Service) clonePublication(ctx context.Context, sourcePubID, targetBrandID string, route db.GeoRoute) (CloneResult, error) {
	if s == nil || s.Store == nil || s.LLM == nil {
		return CloneResult{}, errors.New("сервіс реплікації не ініціалізовано")
	}
	if !models.IsValidSafeID(sourcePubID) || !models.IsValidSafeID(targetBrandID) {
		return CloneResult{}, errors.New("некоректний source_publication_id або target_brand_id")
	}
	if res, err := s.existingClone(ctx, sourcePubID, targetBrandID); res.Reused || err != nil {
		return res, err
	}
	allowed, err := s.Store.ReplicationAllowed(ctx, sourcePubID, targetBrandID)
	if err != nil {
		return CloneResult{}, err
	}
	if !allowed {
		return CloneResult{}, db.ErrGeoPaused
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
		rep, err := s.Store.RecordReplication(ctx, db.VariantReplication{
			SourcePublicationID: sourcePubID, SourceVariantID: srcVar.ID,
			TargetBrandID: targetBrandID, TargetLanguage: targetBrand.Language,
			Status: "FAILED", ErrorReason: cause.Error(),
		}, s.now())
		if err != nil {
			return CloneResult{}, errors.Join(cause, err)
		}
		if rep.Status == "CREATED" {
			return s.existingClone(ctx, sourcePubID, targetBrandID)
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

	srcTopic, srcShots, err := s.loadCleanSourceShots(ctx, srcVar.ID, srcSB)
	if err != nil {
		return fail(err)
	}
	if err := s.allowed(ctx, targetBrand.ID, srcSB.directed(), srcShots); err != nil {
		return fail(err)
	}
	tgtTopic, shotMap, err := s.ensureTargetTopicAndShots(ctx, targetBrand, srcTopic, srcShots, now)
	if err != nil {
		return fail(err)
	}

	if route.SourcePublicationID == "" {
		route, err = s.Store.GeoRouteFor(ctx, targetBrand.ID, tgtTopic.ID, srcVar.platform, now)
		if err != nil {
			return CloneResult{}, err
		}
	}
	cta, ctaRule, ctaText, preset, err := s.planTarget(ctx, targetBrand, tgtTopic, route)
	if err != nil {
		return fail(err)
	}
	srcSB.moveShots(shotMap)
	if route.Preset != "" {
		srcSB, err = s.fitScenes(ctx, tgtTopic.ID, srcSB, preset)
		if err != nil {
			return fail(err)
		}
	}
	var job string
	translated, model, err := s.translateStoryboard(ctx, gate, srcVar.Language, targetBrand, tgtTopic, srcSB,
		cta.Applied, ctaRule, ctaText, preset, route.Preset != "", &job)
	if err != nil {
		return fail(err)
	}

	// A competing request may have finished, or the operator may have paused
	// the route while the model was running. Implicit slots are also checked in SQL.
	if res, err := s.existingClone(ctx, sourcePubID, targetBrandID); res.Reused || err != nil {
		return res, err
	}
	if route.SourcePublicationID == "" {
		allowed, err = s.Store.ReplicationAllowed(ctx, sourcePubID, targetBrandID)
		if err != nil {
			return CloneResult{}, err
		}
		if !allowed {
			return CloneResult{}, db.ErrGeoPaused
		}
	}
	translated.TopicID = tgtTopic.ID
	translated.ScriptModel = model
	translated.ShotIDs = srcSB.ShotIDs
	translated.keepPictures(srcSB, sameLanguage(srcVar.Language, targetBrand.Language))
	rawScript, _ := json.Marshal(translated)
	now = s.now() // refresh the UTC budget day after the translation
	rep := &db.VariantReplication{SourcePublicationID: sourcePubID, SourceVariantID: srcVar.ID,
		TargetBrandID: targetBrandID, TargetLanguage: targetBrand.Language}
	targetVar, err := s.Store.CreateStoryboard(ctx, tgtTopic, db.Storyboard{
		VoiceID: targetBrand.VoiceID, Script: string(rawScript), Preset: preset.ID, Route: route,
		CTA: cta, AngleTitle: translated.AngleTitle, HookSummary: translated.HookSummary, ShotIDs: translated.ShotIDs,
		Replica: rep,
	}, now)
	if errors.Is(err, db.ErrReplicaTaken) {
		return s.existingClone(ctx, sourcePubID, targetBrandID)
	}
	if err != nil {
		return fail(err)
	}
	// The clone exists already; without the link its cost stays unknown.
	if err := s.Store.LinkUsage(ctx, job, targetVar.ID); err != nil {
		slog.WarnContext(ctx, "вартість клону не збережено", "variant_id", targetVar.ID, "err", err)
	}
	return CloneResult{
		ReplicationID: rep.ID, SourcePubID: sourcePubID, TargetBrandID: targetBrandID,
		TargetTopicID: tgtTopic.ID, TargetVariantID: targetVar.ID,
	}, nil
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

type sourcePublication struct {
	db.VariantView
	platform string
}

func (s *Service) readSourcePub(ctx context.Context, pubID string) (sourcePublication, storyboard, error) {
	var varID, status, vis, platform string
	err := s.Store.Reader().QueryRowContext(ctx,
		"SELECT variant_id, status, COALESCE(studio_visibility, ''), platform FROM publications WHERE id = ?", pubID).
		Scan(&varID, &status, &vis, &platform)
	if errors.Is(err, sql.ErrNoRows) {
		return sourcePublication{}, storyboard{}, fmt.Errorf("публікацію %s не знайдено", pubID)
	}
	if err != nil {
		return sourcePublication{}, storyboard{}, err
	}
	if status != "PUBLISHED" || vis != "public" {
		return sourcePublication{}, storyboard{}, fmt.Errorf("реплікація дозволена лише для PUBLISHED public (статус=%s, видимість=%s)", status, vis)
	}
	srcVar, err := s.Store.GetVariantView(ctx, varID)
	if err != nil {
		return sourcePublication{}, storyboard{}, err
	}
	var sb storyboard
	if err := json.Unmarshal([]byte(srcVar.ScriptJSON), &sb); err != nil {
		return sourcePublication{}, storyboard{}, fmt.Errorf("некоректний script_json джерела: %w", err)
	}
	if sb.TopicID == "" && strings.HasPrefix(srcVar.SourceID, "src_") {
		sb.TopicID = strings.TrimPrefix(srcVar.SourceID, "src_")
	}
	if sb.TopicID == "" || db.TopicSourceID(sb.TopicID) != srcVar.SourceID || len(sb.Scenes) == 0 || len(sb.ShotIDs) != len(sb.Scenes) {
		return sourcePublication{}, storyboard{}, errors.New("сторіборд джерела не містить topic_id або відповідних scenes/shot_ids")
	}
	return sourcePublication{srcVar, platform}, sb, nil
}
