package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"farms/internal/models"
)

// TakenSlot is a post that already has its time in a channel.
type TakenSlot struct {
	ID, Status string
	At         time.Time
}

// takenPost is a post that keeps its video from another plan in the same channel. A person has cancelled the others, or
// they have failed, before anything was sent.
const takenPost = `status<>'SUPERSEDED' AND NOT (status IN ('CANCELLED','FAILED','QUARANTINE') AND commit_point_reached=0)`

// ErrMaybeOnline refuses a plan for a video that could have reached the channel already.
var ErrMaybeOnline = errors.New("це відео могло вже вийти в цьому каналі, тому нового плану не буде")

// Stopped is a post that nobody waits for, but whose video may be online.
func (t TakenSlot) Stopped() bool {
	return t.Status == "CANCELLED" || t.Status == "FAILED" || t.Status == "QUARANTINE"
}

// ErrPostGone means that a post has left the plan or has already been sent.
var ErrPostGone = errors.New("ця публікація вже не чекає на вихід, оновіть календар")

// dropFailed ends the posts that have failed before the sending: a repeat would send their words with another film.
func dropFailed(ctx context.Context, c *sql.Conn, variant string, now time.Time) error {
	_, err := c.ExecContext(ctx, `UPDATE publications SET status='SUPERSEDED',updated_at=? WHERE variant_id=? AND status IN ('FAILED','QUARANTINE')
 AND commit_point_reached=0`, FormatTime(now), variant)
	return err
}

// CancelPost takes a post out of the plan. The word of a person stays: the autopilot does not plan
// this video in this channel again.
func (s *Store) CancelPost(ctx context.Context, id, expectedAt string, now time.Time) error {
	return s.WithWriteTx(ctx, func(c *sql.Conn) error {
		res, err := c.ExecContext(ctx, `UPDATE publications SET status='CANCELLED',next_retry_at=NULL,updated_at=?
 WHERE id=? AND scheduled_at=? AND status IN ('SCHEDULED','EXPORTED') AND commit_point_reached=0 AND worker_boot_id IS NULL`, FormatTime(now), id, expectedAt)
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil || n != 1 {
			return errors.Join(err, ErrPostGone)
		}
		return nil
	})
}

// ChannelSlots is everything that limits the time of a post in one channel.
type ChannelSlots struct {
	Status, WindowStart, WindowEnd, Hours, Timezone string
	WarmupStartedAt                                 *string
	WarmupDays, MaxPerDay                           int
	Taken                                           []TakenSlot
}

type slotReader interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

// ChannelSlots reads the limits and the taken times of a channel outside of a transaction.
func (s *Store) ChannelSlots(ctx context.Context, accountID string) (ChannelSlots, error) {
	return ReadChannelSlots(ctx, s.reader, accountID)
}

// ReadChannelSlots reads them on the given connection, so a check and a write see the same channel.
func ReadChannelSlots(ctx context.Context, q slotReader, accountID string) (ChannelSlots, error) {
	var c ChannelSlots
	err := q.QueryRowContext(ctx, `SELECT a.account_status,a.warmup_started_at,a.warmup_days,a.max_posts_per_day,
 a.posting_window_start,a.posting_window_end,b.target_timezone,
 coalesce((SELECT week_mask FROM account_posting_hours h WHERE h.account_id=a.id),'')
 FROM platform_accounts a JOIN brands b ON b.id=a.brand_id WHERE a.id=?`, accountID).
		Scan(&c.Status, &c.WarmupStartedAt, &c.WarmupDays, &c.MaxPerDay, &c.WindowStart, &c.WindowEnd, &c.Timezone, &c.Hours)
	if errors.Is(err, sql.ErrNoRows) {
		return c, errors.New("канал не знайдено")
	}
	if err != nil {
		return c, err
	}
	rows, err := q.QueryContext(ctx, `SELECT id,status,iif(status='PUBLISHED',coalesce(published_at,scheduled_at),scheduled_at) FROM publications
 WHERE account_id=? AND status NOT IN ('SUPERSEDED','FAILED','CANCELLED') ORDER BY scheduled_at`, accountID)
	if err != nil {
		return c, err
	}
	defer rows.Close()
	for rows.Next() {
		var t TakenSlot
		var raw string
		if err := rows.Scan(&t.ID, &t.Status, &raw); err != nil {
			return c, err
		}
		if t.At, err = ParseTime(raw); err != nil {
			continue
		}
		c.Taken = append(c.Taken, t)
	}
	return c, rows.Err()
}

// ErrAlreadyScheduled means that the video already has a post in this channel.
var ErrAlreadyScheduled = errors.New("це відео вже заплановане в цьому каналі")

// ErrChoiceStale means that the video has changed since the person looked at it.
var ErrChoiceStale = errors.New("відео змінилося, відкрийте планування ще раз")

// ScheduleChosen gives one video one time in one channel. check sees the channel inside the same
// transaction, so two presses cannot take the same slot. A repeat of the same choice returns the first post.
func (s *Store) ScheduleChosen(ctx context.Context, p Publication, visibility string, v Variant, check func(ChannelSlots) error, now time.Time) (Publication, bool, error) {
	p.ID = "pub_" + shortHashHex(p.VariantID+":"+p.AccountID+":"+p.Platform+":"+FormatTime(now), 10)
	if !models.IsValidSafeID(p.ID) {
		return Publication{}, false, fmt.Errorf("небезпечний publication_id %q", p.ID)
	}
	ts, repeated := FormatTime(now), false
	err := s.WithWriteTx(ctx, func(c *sql.Conn) error {
		var id, status, at, shown string
		err := c.QueryRowContext(ctx, `SELECT id,status,scheduled_at,coalesce(studio_visibility,'') FROM publications
 WHERE variant_id=? AND account_id=? AND `+takenPost, p.VariantID, p.AccountID).Scan(&id, &status, &at, &shown)
		if err == nil {
			if (status == "SCHEDULED" || status == "EXPORTED") && at == p.ScheduledAt && shown == visibility {
				p.ID, p.Status, repeated = id, status, true
				return nil
			}
			if (TakenSlot{Status: status}).Stopped() {
				return ErrMaybeOnline
			}
			return ErrAlreadyScheduled
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		var ok bool
		if err := c.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM variants v JOIN platform_accounts a ON a.id=? AND a.brand_id=v.brand_id
 WHERE v.id=? AND v.status='READY' AND v.storyboard_hold=0 AND v.qc_status IN ('PASSED','FAILED')
 AND COALESCE(v.video_path,'')!='' AND v.updated_at=? AND v.script_json=? AND v.video_path=?)`,
			p.AccountID, p.VariantID, v.UpdatedAt, v.ScriptJSON, v.VideoPath).Scan(&ok); err != nil {
			return err
		}
		if !ok {
			return ErrChoiceStale
		}
		slots, err := ReadChannelSlots(ctx, c, p.AccountID)
		if err != nil {
			return err
		}
		if err := check(slots); err != nil {
			return err
		}
		// The new plan takes the place of a cancelled or a failed one, so the old one cannot be repeated next to it.
		if _, err := c.ExecContext(ctx, `UPDATE publications SET status='SUPERSEDED',updated_at=? WHERE variant_id=? AND account_id=? AND status<>'SUPERSEDED'`,
			ts, p.VariantID, p.AccountID); err != nil {
			return err
		}
		if _, err := c.ExecContext(ctx, `INSERT INTO publications(id,variant_id,account_id,platform,caption_text,scheduled_at,
 redirect_slug,tracking_url,tracker_origin,studio_visibility,status,created_at,updated_at)
 VALUES(?,?,?,?,?,?,?,?,?,NULLIF(?,''),'SCHEDULED',?,?)`, p.ID, p.VariantID, p.AccountID, p.Platform, p.CaptionText, p.ScheduledAt,
			p.RedirectSlug, p.TrackingURL, p.TrackerOrigin, strings.TrimSpace(visibility), ts, ts); err != nil {
			return err
		}
		p.Status, p.CreatedAt, p.UpdatedAt = string(models.PubScheduled), ts, ts
		return StampCampaign(ctx, c, p.ID, p.AccountID, now)
	})
	return p, repeated, err
}

// LivePosts returns the posts of the videos that hold their channel: variant -> account -> post.
func (s *Store) LivePosts(ctx context.Context, variants []string) (map[string]map[string]TakenSlot, error) {
	out := make(map[string]map[string]TakenSlot, len(variants))
	for _, v := range variants {
		rows, err := s.reader.QueryContext(ctx, `SELECT account_id,id,status,scheduled_at FROM publications WHERE variant_id=? AND `+takenPost, v)
		if err != nil {
			return nil, err
		}
		out[v] = map[string]TakenSlot{}
		for rows.Next() {
			var account, raw string
			var t TakenSlot
			if err := rows.Scan(&account, &t.ID, &t.Status, &raw); err != nil {
				_ = rows.Close()
				return nil, err
			}
			t.At, _ = ParseTime(raw)
			out[v][account] = t
		}
		if err := errors.Join(rows.Err(), rows.Close()); err != nil {
			return nil, err
		}
	}
	return out, nil
}
