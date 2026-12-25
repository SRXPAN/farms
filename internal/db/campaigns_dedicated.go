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
			_ = s.reader.QueryRowContext(ctx, `SELECT
 (SELECT count(*) FROM variants WHERE campaign_id=?1 AND status NOT IN ('FAILED','QUARANTINE','REJECTED'))`,
				c.ID).Scan(&inFlight)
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

// SetVariantCampaign binds a freshly created variant to a dedicated_video campaign and its target channel.
func (s *Store) SetVariantCampaign(ctx context.Context, variantID, campaignID string) error {
	return s.WithWriteTx(ctx, func(c *sql.Conn) error {
		_, err := c.ExecContext(ctx, `UPDATE variants SET campaign_id=? WHERE id=?`, campaignID, variantID)
		return err
	})
}
