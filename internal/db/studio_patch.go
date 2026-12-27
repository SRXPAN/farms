package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"farms/internal/monetize"
)

// The HTTP layer partitions the allowed keys. Partial values are merged inside the writer
// transaction so saving a mix while another editor changes the voice cannot lose either edit.
type StudioPatch struct {
	Production json.RawMessage
	Speech     json.RawMessage
	Policy     json.RawMessage
	Editor     json.RawMessage
	Media      map[string]bool
	Feeds      map[string]FeedPatch
	Sources    json.RawMessage
}

type FeedPatch struct {
	Active    *bool `json:"active"`
	AutoDraft *bool `json:"auto_draft"`
}

func (s *Store) ApplyStudioPatch(ctx context.Context, id string, patch StudioPatch, now time.Time) error {
	return s.WithWriteTx(ctx, func(c *sql.Conn) error {
		if len(patch.Production) != 0 {
			st, err := readStudio(ctx, c, id)
			if err != nil {
				return err
			}
			if err := json.Unmarshal(patch.Production, &st); err != nil {
				return errors.New("некоректні значення налаштувань")
			}
			if err := st.Validate(); err != nil {
				return err
			}
			if err := writeStudio(ctx, c, id, st, now); err != nil {
				return err
			}
		}
		if len(patch.Speech) != 0 {
			if err := patchSpeech(ctx, c, id, patch.Speech, now); err != nil {
				return err
			}
		}
		if len(patch.Editor) != 0 {
			if err := patchEditor(ctx, c, id, patch.Editor, now); err != nil {
				return err
			}
		}
		if len(patch.Policy) != 0 {
			var p monetize.Policy
			err := c.QueryRowContext(ctx, `SELECT target_duration_preset,cta_rotation_mode,auto_approve_policy
 FROM brands WHERE id=?`, id).Scan(&p.Preset, &p.CTA, &p.Approve)
			if err != nil {
				return err
			}
			if json.Unmarshal(patch.Policy, &p) != nil {
				return errors.New("некоректні правила бренду")
			}
			if err := p.Validate(false); err != nil {
				return err
			}
			if _, err := c.ExecContext(ctx, `UPDATE brands SET target_duration_preset=?,cta_rotation_mode=?,
 auto_approve_policy=?,auto_approve=?,updated_at=? WHERE id=?`,
				p.Preset, p.CTA, p.Approve, p.Approve == monetize.ApproveQC, FormatTime(now), id); err != nil {
				return err
			}
		}
		if len(patch.Media) != 0 {
			opt := func(key string) any {
				if b, ok := patch.Media[key]; ok {
					return b
				}
				return nil
			}
			res, err := c.ExecContext(ctx, `UPDATE brands SET vad_trim_enabled=coalesce(?,vad_trim_enabled),
 music_enabled=coalesce(?,music_enabled), memes_enabled=coalesce(?,memes_enabled),
 overlays_enabled=coalesce(?,overlays_enabled), updated_at=? WHERE id=?`,
				opt("vad_trim"), opt("music"), opt("memes"), opt("overlays"), FormatTime(now), id)
			if err := affected(res, err, "бренд не знайдено"); err != nil {
				return err
			}
		}
		if len(patch.Sources) != 0 {
			if err := patchSourceSettings(ctx, c, id, patch.Sources, now); err != nil {
				return err
			}
		}
		for feedID, f := range patch.Feeds {
			if f.Active == nil && f.AutoDraft == nil {
				return errors.New("не задано стан стрічки")
			}
			var status any
			if f.Active != nil {
				status = map[bool]string{true: "ACTIVE", false: "PAUSED"}[*f.Active]
			}
			res, err := c.ExecContext(ctx, `UPDATE brand_feeds SET status=coalesce(?,status), auto_draft=coalesce(?,auto_draft),
 updated_at=? WHERE id=? AND brand_id=?`, status, f.AutoDraft, FormatTime(now), feedID, id)
			if err := affected(res, err, "стрічку не знайдено"); err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *Store) ApplyStudioChannel(ctx context.Context, id string, limits json.RawMessage, mask *string, warmup *int, now time.Time) error {
	if mask != nil && *mask != "" && !ValidWeekMask(*mask) {
		return errors.New("позначте хоча б одну з 168 годин")
	}
	if warmup != nil && (*warmup < 0 || *warmup > 30) {
		return errors.New("прогрів має тривати від 0 до 30 днів")
	}
	return s.WithWriteTx(ctx, func(c *sql.Conn) error {
		if len(limits) > 0 {
			var l AccountLimits
			err := c.QueryRowContext(ctx, `SELECT max_posts_per_day, posting_window_start, posting_window_end, cta_mode
 FROM platform_accounts WHERE id=?`, id).Scan(&l.MaxPostsPerDay, &l.WindowStart, &l.WindowEnd, &l.CTAMode)
			if err != nil {
				return err
			}
			if json.Unmarshal(limits, &l) != nil {
				return errors.New("некоректні ліміти каналу")
			}
			if err := writeAccountLimits(ctx, c, id, l, now); err != nil {
				return err
			}
		}
		if mask != nil {
			if err := writeHours(ctx, c, id, *mask, now); err != nil {
				return err
			}
		}
		if warmup != nil {
			res, err := c.ExecContext(ctx, "UPDATE platform_accounts SET warmup_days=?, updated_at=? WHERE id=?", *warmup, FormatTime(now), id)
			return affected(res, err, "канал не знайдено")
		}
		return nil
	})
}
