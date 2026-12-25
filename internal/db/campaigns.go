package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"farms/internal/models"
)

// Campaign is a temporary client order riding on a channel (0025 channel_campaigns).
type Campaign struct {
	ID            string  `json:"id"`
	ChannelID     string  `json:"channel_id"`
	ClientName    string  `json:"client_name"`
	CTAText       string  `json:"cta_text"`
	OfferURL      string  `json:"offer_url"`
	EveryN        int     `json:"every_n_videos"`
	Target        *int    `json:"target_videos"`
	Delivered     int     `json:"delivered_videos"`
	Seen          int     `json:"seen_videos"`
	EndsAt        *string `json:"ends_at"`
	Active        bool    `json:"active"`
	EndedAt       *string `json:"ended_at"`
	EndReason     string  `json:"end_reason"`
	CreatedAt     string  `json:"created_at"`
	UpdatedAt     string  `json:"updated_at"`
	ReturnMission string  `json:"return_mission"` // the base mission the channel returns to
}

// CampaignInput is the owner's form. EndsAt is "YYYY-MM-DD" (end of that day in the brand's
// timezone) or an RFC 3339 time; empty means no deadline. At least a target or a deadline is required.
type CampaignInput struct {
	ClientName string `json:"client_name"`
	CTAText    string `json:"cta_text"`
	OfferURL   string `json:"offer_url"`
	EveryN     int    `json:"every_n_videos"`
	Target     *int   `json:"target_videos"`
	EndsAt     string `json:"ends_at"`
}

const campaignColumns = `c.id, c.channel_id, c.client_name, c.cta_text, c.offer_url, c.every_n_videos, c.target_videos,
 c.delivered_videos, c.seen_videos, c.ends_at, c.active, c.ended_at, c.end_reason, c.created_at, c.updated_at, a.base_mission`

func scanCampaign(row interface{ Scan(...any) error }) (Campaign, error) {
	var c Campaign
	var target sql.NullInt64
	err := row.Scan(&c.ID, &c.ChannelID, &c.ClientName, &c.CTAText, &c.OfferURL, &c.EveryN, &target, &c.Delivered, &c.Seen,
		&c.EndsAt, &c.Active, &c.EndedAt, &c.EndReason, &c.CreatedAt, &c.UpdatedAt, &c.ReturnMission)
	if target.Valid {
		n := int(target.Int64)
		c.Target = &n
	}
	return c, err
}

func activeCampaign(ctx context.Context, q studioReader, channelID string) (*Campaign, error) {
	c, err := scanCampaign(q.QueryRowContext(ctx, `SELECT `+campaignColumns+` FROM channel_campaigns c
 JOIN platform_accounts a ON a.id=c.channel_id WHERE c.channel_id=? AND c.active=1`, channelID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &c, nil
}

// ActiveCampaign returns the running campaign of a channel, or nil.
func (s *Store) ActiveCampaign(ctx context.Context, channelID string) (*Campaign, error) {
	return activeCampaign(ctx, s.reader, channelID)
}

func (in *CampaignInput) normalize(tz string, now time.Time) (endsAt any, err error) {
	in.ClientName = strings.TrimSpace(in.ClientName)
	in.CTAText = strings.TrimSpace(in.CTAText)
	in.OfferURL = strings.TrimSpace(in.OfferURL)
	if in.ClientName == "" || utf8.RuneCountInString(in.ClientName) > 80 {
		return nil, errors.New("вкажіть назву клієнта або кампанії (до 80 символів)")
	}
	if utf8.RuneCountInString(in.CTAText) > 280 {
		return nil, errors.New("текст заклику — до 280 символів")
	}
	if in.CTAText == "" && in.OfferURL == "" {
		return nil, errors.New("потрібен текст заклику або посилання клієнта")
	}
	if in.OfferURL != "" {
		if in.OfferURL, err = validateOfferURL(in.OfferURL); err != nil {
			return nil, err
		}
	}
	if in.EveryN == 0 {
		in.EveryN = 1
	}
	if in.EveryN < 1 || in.EveryN > 20 {
		return nil, errors.New("частота: кожне 1–20-те відео")
	}
	if in.Target != nil && (*in.Target < 1 || *in.Target > 500) {
		return nil, errors.New("ліміт відео: від 1 до 500")
	}
	raw := strings.TrimSpace(in.EndsAt)
	if raw == "" {
		if in.Target == nil {
			return nil, errors.New("задайте ліміт відео або кінцеву дату")
		}
		return nil, nil
	}
	var end time.Time
	if day, dErr := time.Parse("2006-01-02", raw); dErr == nil {
		loc, lErr := time.LoadLocation(tz)
		if lErr != nil {
			loc = time.UTC
		}
		end = time.Date(day.Year(), day.Month(), day.Day(), 23, 59, 59, 0, loc)
	} else if end, err = time.Parse(time.RFC3339, raw); err != nil {
		return nil, errors.New("кінцева дата має бути у форматі РРРР-ММ-ДД")
	}
	if !end.After(now) {
		return nil, errors.New("кінцева дата вже минула")
	}
	return FormatTime(end), nil
}

func campaignChannel(ctx context.Context, c *sql.Conn, channelID string) (tz, status, mission string, err error) {
	err = c.QueryRowContext(ctx, `SELECT b.target_timezone, a.account_status, a.mission FROM platform_accounts a
 JOIN brands b ON b.id=a.brand_id WHERE a.id=?`, channelID).Scan(&tz, &status, &mission)
	if errors.Is(err, sql.ErrNoRows) {
		err = fmt.Errorf("канал %q не знайдено", channelID)
	}
	return tz, status, mission, err
}

// StartCampaign begins a client campaign: the channel moves to client_order (P1) until the target
// is delivered, the deadline passes or the owner ends it. Banned and warming channels cannot carry one.
func (s *Store) StartCampaign(ctx context.Context, channelID string, in CampaignInput, now time.Time) (Campaign, error) {
	if !models.IsValidSafeID(channelID) {
		return Campaign{}, errors.New("некоректний ID каналу")
	}
	var out Campaign
	err := s.WithWriteTx(ctx, func(c *sql.Conn) error {
		tz, status, mission, err := campaignChannel(ctx, c, channelID)
		if err != nil {
			return err
		}
		if status == "BANNED" {
			return errors.New("канал заблоковано: спершу відновіть його")
		}
		if status == "WARMING_UP" || mission == MissionWarmup {
			return errors.New("канал прогрівається: кампанію можна почати після прогріву")
		}
		if cur, err := activeCampaign(ctx, c, channelID); err != nil || cur != nil {
			if err == nil {
				err = errors.New("на каналі вже йде кампанія: змініть або завершіть її")
			}
			return err
		}
		ends, err := in.normalize(tz, now)
		if err != nil {
			return err
		}
		ts := FormatTime(now)
		id := "camp_" + shortHashHex(fmt.Sprintf("%s:%s:%d", channelID, in.ClientName, now.UnixNano()), 10)
		if _, err := c.ExecContext(ctx, `INSERT INTO channel_campaigns(id, channel_id, client_name, cta_text, offer_url,
 every_n_videos, target_videos, ends_at, created_at, updated_at) VALUES(?,?,?,?,?,?,?,?,?,?)`,
			id, channelID, in.ClientName, in.CTAText, in.OfferURL, in.EveryN, in.Target, ends, ts, ts); err != nil {
			return err
		}
		if err := recomputeMission(ctx, c, channelID, now); err != nil {
			return err
		}
		cur, err := activeCampaign(ctx, c, channelID)
		if err != nil || cur == nil {
			return errors.Join(err, errors.New("кампанію не збережено"))
		}
		out = *cur
		return recordChannelEvent(ctx, c, channelID, "campaign_start", id, "Почато кампанію «"+in.ClientName+"» · "+campaignScope(out), now)
	})
	return out, err
}

func campaignScope(c Campaign) string {
	parts := []string{fmt.Sprintf("кожне %d-те відео", c.EveryN)}
	if c.EveryN == 1 {
		parts[0] = "кожне відео"
	}
	if c.Target != nil {
		parts = append(parts, fmt.Sprintf("ліміт %d", *c.Target))
	}
	if c.EndsAt != nil {
		parts = append(parts, "до "+(*c.EndsAt)[:10])
	}
	return strings.Join(parts, ", ")
}

// UpdateCampaign edits the running campaign. The limit cannot drop below what is already delivered.
func (s *Store) UpdateCampaign(ctx context.Context, channelID string, in CampaignInput, now time.Time) (Campaign, error) {
	var out Campaign
	err := s.WithWriteTx(ctx, func(c *sql.Conn) error {
		tz, _, _, err := campaignChannel(ctx, c, channelID)
		if err != nil {
			return err
		}
		cur, err := activeCampaign(ctx, c, channelID)
		if err != nil || cur == nil {
			return errors.Join(err, errors.New("на каналі немає активної кампанії"))
		}
		ends, err := in.normalize(tz, now)
		if err != nil {
			return err
		}
		if in.Target != nil && *in.Target <= cur.Delivered {
			return fmt.Errorf("ліміт має бути більшим за вже виконані %d", cur.Delivered)
		}
		if _, err := c.ExecContext(ctx, `UPDATE channel_campaigns SET client_name=?, cta_text=?, offer_url=?, every_n_videos=?,
 target_videos=?, ends_at=?, updated_at=? WHERE id=?`, in.ClientName, in.CTAText, in.OfferURL, in.EveryN, in.Target, ends,
			FormatTime(now), cur.ID); err != nil {
			return err
		}
		next, err := activeCampaign(ctx, c, channelID)
		if err == nil && next != nil {
			out = *next
		}
		return err
	})
	return out, err
}

// EndCampaign stops the running campaign at the owner's request and restores the base mission.
func (s *Store) EndCampaign(ctx context.Context, channelID string, now time.Time) (Campaign, error) {
	var out Campaign
	err := s.WithWriteTx(ctx, func(c *sql.Conn) error {
		cur, err := activeCampaign(ctx, c, channelID)
		if err != nil || cur == nil {
			return errors.Join(err, errors.New("на каналі немає активної кампанії"))
		}
		out = *cur
		return endCampaign(ctx, c, *cur, "manual", now)
	})
	out.Active, out.EndReason = false, "manual"
	return out, err
}

func endCampaign(ctx context.Context, c *sql.Conn, cur Campaign, reason string, now time.Time) error {
	ts := FormatTime(now)
	if _, err := c.ExecContext(ctx, `UPDATE channel_campaigns SET active=0, ended_at=?, end_reason=?, updated_at=? WHERE id=? AND active=1`,
		ts, reason, ts, cur.ID); err != nil {
		return err
	}
	if err := recomputeMission(ctx, c, cur.ChannelID, now); err != nil {
		return err
	}
	why := map[string]string{"manual": "вручну", "deadline": "настала кінцева дата", "target": "ліміт виконано"}[reason]
	msg := fmt.Sprintf("Кампанію «%s» завершено (%s): %d відео. Канал повернувся в «%s»", cur.ClientName, why, cur.Delivered,
		MissionLabel(cur.ReturnMission))
	return recordChannelEvent(ctx, c, cur.ChannelID, "campaign_end", cur.ID, msg, now)
}

// ExpireCampaigns ends every campaign whose deadline has passed. The scheduler calls it each tick;
// reaching the target is handled by the campaign_delivery trigger.
func (s *Store) ExpireCampaigns(ctx context.Context, now time.Time) (int, error) {
	n := 0
	err := s.WithWriteTx(ctx, func(c *sql.Conn) error {
		rows, err := c.QueryContext(ctx, `SELECT `+campaignColumns+` FROM channel_campaigns c
 JOIN platform_accounts a ON a.id=c.channel_id WHERE c.active=1 AND c.ends_at IS NOT NULL AND c.ends_at<=?`, FormatTime(now))
		if err != nil {
			return err
		}
		var due []Campaign
		for rows.Next() {
			cur, err := scanCampaign(rows)
			if err != nil {
				rows.Close()
				return err
			}
			due = append(due, cur)
		}
		if err := errors.Join(rows.Err(), rows.Close()); err != nil {
			return err
		}
		for _, cur := range due {
			if err := endCampaign(ctx, c, cur, "deadline", now); err != nil {
				return err
			}
			n++
		}
		return nil
	})
	return n, err
}

// StampCampaign marks a new publication as the campaign's N-th video and appends the client's CTA
// to its caption. Call it inside the transaction that inserts the publication. A channel in warmup
// carries no CTA; a campaign whose target is already covered by delivered and queued videos stops stamping.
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
