package db

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	CampaignModeCaptionCTA = "caption_cta"
	CampaignModeDedicated  = "dedicated_video"
)

func (in *CampaignInput) normalizeMode() error {
	mode := strings.TrimSpace(in.Mode)
	if mode == "" {
		mode = CampaignModeCaptionCTA
	}
	if mode != CampaignModeCaptionCTA && mode != CampaignModeDedicated {
		return errors.New("режим кампанії має бути caption_cta або dedicated_video")
	}
	in.Mode = mode
	in.Brief = strings.TrimSpace(in.Brief)
	in.ShotTags = strings.TrimSpace(in.ShotTags)
	if utf8.RuneCountInString(in.Brief) > 600 {
		return errors.New("бриф клієнта — до 600 символів")
	}
	if utf8.RuneCountInString(in.ShotTags) > 240 {
		return errors.New("теги кадрів — до 240 символів")
	}
	if in.Mode == CampaignModeDedicated && in.Brief == "" {
		return errors.New("для режиму «Ролик під клієнта» заповніть бриф клієнта")
	}
	return nil
}

// ErrCampaignClosed means the campaign ended or its quota filled while the script was being written.
var ErrCampaignClosed = errors.New("кампанія клієнта вже завершена або її ліміт відео вичерпано")

// Videos of a campaign that still hold a place in its quota. A variant stays READY after it is
// published, so a delivered one is left to delivered_videos (trigger campaign_delivery) and is not
// counted twice. A cancelled slot is final and gives its place back.
const campaignInFlightSQL = `SELECT count(*) FROM variants v WHERE v.campaign_id=?1
 AND v.status NOT IN ('FAILED','QUARANTINE') AND NOT EXISTS(SELECT 1 FROM publications p
 WHERE p.variant_id=v.id AND p.campaign_id=?1 AND p.status IN ('PUBLISHED','DRAFT_UPLOADED','CANCELLED'))`

// ActiveDedicatedCampaignForBrand returns the first active dedicated_video campaign on an
// eligible non-banned, non-warming channel of the brand that still has remaining quota.
func (s *Store) ActiveDedicatedCampaignForBrand(ctx context.Context, brandID string, now time.Time) (*Campaign, string, int, error) {
	rows, err := s.reader.QueryContext(ctx, `SELECT `+campaignColumns+`, a.platform, coalesce(a.lock_format_sec, a.format_sec, 0)
 FROM channel_campaigns c
 JOIN platform_accounts a ON a.id=c.channel_id
 WHERE a.brand_id=? AND c.active=1 AND c.mode='dedicated_video'
   AND a.account_status!='BANNED' AND a.account_status!='WARMING_UP' AND a.mission!='warmup'
   AND (c.ends_at IS NULL OR c.ends_at>?)
 ORDER BY c.created_at ASC`, brandID, FormatTime(now))
	if err != nil {
		return nil, "", 0, err
	}
	defer rows.Close()
	for rows.Next() {
		var c Campaign
		var target sql.NullInt64
		var platform string
		var fmtSec int
		if err := rows.Scan(&c.ID, &c.ChannelID, &c.ClientName, &c.CTAText, &c.OfferURL, &c.Mode, &c.Brief, &c.ShotTags,
			&c.EveryN, &target, &c.Delivered, &c.Seen,
			&c.EndsAt, &c.Active, &c.EndedAt, &c.EndReason, &c.CreatedAt, &c.UpdatedAt, &c.ReturnMission,
			&platform, &fmtSec); err != nil {
			return nil, "", 0, err
		}
		if target.Valid {
			n := int(target.Int64)
			c.Target = &n
		}
		if c.Target != nil {
			var inFlight int
			if err := s.reader.QueryRowContext(ctx, campaignInFlightSQL, c.ID).Scan(&inFlight); err != nil {
				return nil, "", 0, err
			}
			if c.Delivered+inFlight >= *c.Target {
				continue
			}
		}
		return &c, platform, fmtSec, nil
	}
	return nil, "", 0, rows.Err()
}

// StampCampaign links a new publication to the active campaign of its channel.
// For caption_cta campaigns, every N-th video receives the client's CTA in its caption.
// For dedicated_video campaigns, ONLY variants built for that campaign are linked, without
// duplicating CTA text already embedded into caption_text.
func StampCampaign(ctx context.Context, c *sql.Conn, pubID, channelID string, now time.Time) error {
	cur, err := activeCampaign(ctx, c, channelID)
	if err != nil || cur == nil {
		return err
	}
	if cur.EndsAt != nil && *cur.EndsAt <= FormatTime(now) {
		return endCampaign(ctx, c, *cur, "deadline", now)
	}
	var mission string
	if err := c.QueryRowContext(ctx, `SELECT mission FROM platform_accounts WHERE id=?`, channelID).Scan(&mission); err != nil ||
		mission == MissionWarmup {
		return err
	}
	var variantCampaign sql.NullString
	var existingCaption string
	if err := c.QueryRowContext(ctx, `SELECT v.campaign_id, p.caption_text
 FROM publications p JOIN variants v ON v.id=p.variant_id WHERE p.id=?`, pubID).Scan(&variantCampaign, &existingCaption); err != nil {
		return err
	}
	if variantCampaign.Valid && variantCampaign.String == cur.ID {
		line := strings.TrimSpace(cur.CTAText + " " + cur.OfferURL)
		if line != "" && !strings.Contains(strings.ToLower(existingCaption), strings.ToLower(line)) {
			_, err = c.ExecContext(ctx, `UPDATE publications SET campaign_id=?1,
 caption_text=CASE WHEN trim(caption_text)='' THEN ?2 ELSE caption_text || char(10) || char(10) || ?2 END WHERE id=?3`,
				cur.ID, line, pubID)
			return err
		}
		_, err = c.ExecContext(ctx, `UPDATE publications SET campaign_id=? WHERE id=?`, cur.ID, pubID)
		return err
	}
	if cur.Mode == CampaignModeDedicated {
		return nil
	}
	seen := cur.Seen + 1
	if _, err := c.ExecContext(ctx, `UPDATE channel_campaigns SET seen_videos=?, updated_at=? WHERE id=?`,
		seen, FormatTime(now), cur.ID); err != nil {
		return err
	}
	if seen%cur.EveryN != 0 {
		return nil
	}
	if cur.Target != nil {
		var queued int
		if err := c.QueryRowContext(ctx, `SELECT count(*) FROM publications WHERE campaign_id=?
 AND status IN ('SCHEDULED','PUBLISHING','EXPORTED','ACTION_REQUIRED','NEEDS_HUMAN')`, cur.ID).Scan(&queued); err != nil {
			return err
		}
		if cur.Delivered+queued >= *cur.Target {
			return nil
		}
	}
	line := strings.TrimSpace(cur.CTAText + " " + cur.OfferURL)
	_, err = c.ExecContext(ctx, `UPDATE publications SET campaign_id=?1,
 caption_text=CASE WHEN trim(caption_text)='' THEN ?2 ELSE caption_text || char(10) || char(10) || ?2 END WHERE id=?3`,
		cur.ID, line, pubID)
	return err
}

// bindCampaign ties a new variant to its client campaign inside the caller's transaction. The quota
// is checked again under the write lock, so parallel generations cannot order one video too many.
func bindCampaign(ctx context.Context, c *sql.Conn, v Variant, campaignID string, now time.Time) error {
	if campaignID == "" {
		return nil
	}
	var delivered, inFlight int
	var target sql.NullInt64
	err := c.QueryRowContext(ctx, `SELECT c.delivered_videos, c.target_videos FROM channel_campaigns c
 JOIN platform_accounts a ON a.id=c.channel_id
 WHERE c.id=? AND a.brand_id=? AND c.active=1 AND c.mode='dedicated_video' AND (c.ends_at IS NULL OR c.ends_at>?)`,
		campaignID, v.BrandID, FormatTime(now)).Scan(&delivered, &target)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrCampaignClosed
	}
	if err != nil {
		return err
	}
	if err := c.QueryRowContext(ctx, campaignInFlightSQL, campaignID).Scan(&inFlight); err != nil {
		return err
	}
	if target.Valid && int64(delivered+inFlight) >= target.Int64 {
		return ErrCampaignClosed
	}
	_, err = c.ExecContext(ctx, `UPDATE variants SET campaign_id=? WHERE id=?`, campaignID, v.ID)
	return err
}
