package db

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"farms/internal/monetize"
)

// TopicRecipeID is the recipe of Topic-First Autopilot videos.
const TopicRecipeID = "topic_autopilot"

// TopicOrigin marks synthetic topic sources (never ingested by yt-dlp, never re-fanned out).
const TopicOrigin = "topic"

// TopicSourceID is the synthetic donor that anchors every video of a topic in the
// sources -> source_clips -> variants chain, so rendering, validation, approval, outbox export,
// Drip-Feed and the MVP gate reuse the donor pipeline unchanged.
func TopicSourceID(topicID string) string { return "src_" + topicID }

// CreateTopicVideo creates the synthetic source (once per topic), a READY clip slot and a MUTATED
// variant carrying the storyboard JSON. The next pipeline pass renders it (TTS + multi_scene).
func (s *Store) CreateTopicVideo(ctx context.Context, t Topic, voiceID, storyboardJSON string, now time.Time) (Variant, error) {
	return s.CreateStoryboard(ctx, t, Storyboard{VoiceID: voiceID, Script: storyboardJSON, Preset: monetize.Short40}, now)
}

// Storyboard is a finished script with the length and CTA decision it was written for.
type Storyboard struct {
	ProducerOrder           string
	Research                *ResearchSnapshot
	Text                    *ScriptText // set for a script written before its footage
	Route                   GeoRoute
	VoiceID, Script, Preset string
	Hold                    bool // operator draft, skipped by automatic passes
	CTA                     VideoCTA
	AngleTitle, HookSummary string
	ShotIDs                 []string
	CampaignID              string // dedicated client campaign this video is made for
	// Replica, when set, is recorded CREATED in the same transaction (a hit cloned to another brand).
	Replica *VariantReplication
}

func (s *Store) CreateStoryboard(ctx context.Context, t Topic, b Storyboard, now time.Time) (Variant, error) {
	ts := FormatTime(now)
	srcID := TopicSourceID(t.ID)
	var v Variant
	err := s.WithWriteTx(ctx, func(conn *sql.Conn) error {
		if _, err := conn.ExecContext(ctx, `
INSERT INTO sources(id, url, origin_platform, external_id, title, source_type, triage_json, status, created_at, updated_at)
VALUES(?, ?, ?, ?, ?, 'topic', '{}', 'CLIPPED', ?, ?)
ON CONFLICT DO NOTHING`, srcID, "topic://"+t.ID, TopicOrigin, t.ID, "Тема: "+t.Query, ts, ts); err != nil {
			return err
		}
		var seq int64
		if err := conn.QueryRowContext(ctx, "SELECT coalesce(max(start_ms)/1000, 0) + 1 FROM source_clips WHERE source_id = ?", srcID).Scan(&seq); err != nil {
			return err
		}
		// Clip window is a per-topic sequence slot (topic videos have no donor timeline).
		clipID := "clip_" + shortHashHex(fmt.Sprintf("%s:%d:%s", srcID, seq, ts), 12)
		if _, err := conn.ExecContext(ctx, `
INSERT INTO source_clips(id, source_id, start_ms, end_ms, recipe_id, status, created_at, updated_at)
VALUES(?, ?, ?, ?, ?, 'READY', ?, ?)`, clipID, srcID, seq*1000, seq*1000+999, TopicRecipeID, ts, ts); err != nil {
			return err
		}
		v = Variant{
			ID: "var_" + shortHashHex(clipID+":"+t.BrandID, 10), ClipID: clipID, BrandID: t.BrandID,
			RecipeID: TopicRecipeID, Language: t.Language, HookType: "topic_storyboard", VoiceID: b.VoiceID,
			TemplateID: "default", ScriptJSON: b.Script, Status: "MUTATED", CreatedAt: ts, UpdatedAt: ts,
		}
		if _, err := conn.ExecContext(ctx, `
INSERT INTO variants(id, clip_id, brand_id, recipe_id, language, hook_type, voice_id, template_id, script_json, status, created_at, updated_at, storyboard_hold, duration_preset)
VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, 'MUTATED', ?, ?, ?, ?)`,
			v.ID, v.ClipID, v.BrandID, v.RecipeID, v.Language, v.HookType, v.VoiceID, v.TemplateID, v.ScriptJSON, ts, ts, b.Hold, b.Preset); err != nil {
			return err
		}
		if err := bindResearch(ctx, conn, t.ID, v.ID, b.Research); err != nil {
			return err
		}
		if err := addScriptText(ctx, conn, v.ID, b.Text); err != nil {
			return err
		}
		if err := saveGeoRoute(ctx, conn, v, b, now); err != nil {
			return err
		}
		if err := bindCampaign(ctx, conn, v, b.CampaignID, now); err != nil {
			return err
		}
		if err := bindProducerOrder(ctx, conn, t, b, v, now); err != nil {
			return err
		}
		if err := reserveShots(ctx, conn, t.ID, v.ID, b.ShotIDs); err != nil {
			return err
		}
		if b.AngleTitle != "" {
			if err := addAngle(ctx, conn, TopicAngle{TopicID: t.ID, VariantID: v.ID, AngleTitle: b.AngleTitle, HookSummary: b.HookSummary}, now); err != nil {
				return err
			}
		}
		if err := saveCTA(ctx, conn, v.ID, v.BrandID, b.CTA); err != nil {
			return err
		}
		return recordReplica(ctx, conn, b.Replica, v.ID, ts)
	})
	return v, err
}
