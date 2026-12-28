package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

// MetaChannel names the channel that owns the connected account of a platform. Nothing is sent before the two are tied:
// a wrong account would show the videos of one brand on the page of another.
type MetaChannel struct {
	Account string `json:"account"` // the channel of the farm
	User    string `json:"user"`    // the number of the account at the platform
}

func metaChannelKey(platform string) string { return "meta:channel:" + platform }

func (s *Store) MetaChannel(ctx context.Context, platform string) (MetaChannel, error) {
	var m MetaChannel
	raw, ok, err := s.GetRuntimeState(ctx, metaChannelKey(platform))
	if err == nil && ok {
		_ = json.Unmarshal([]byte(raw), &m)
	}
	return m, err
}

// TieMetaChannel records the owner and lets the held posts of the channel go on.
func (s *Store) TieMetaChannel(ctx context.Context, platform string, m MetaChannel, now time.Time) error {
	raw, err := json.Marshal(m)
	if err != nil {
		return err
	}
	if err = s.SetRuntimeState(ctx, metaChannelKey(platform), string(raw), now); err != nil {
		return err
	}
	return s.WithWriteTx(ctx, func(c *sql.Conn) error {
		_, err := c.ExecContext(ctx, `UPDATE publications SET next_retry_at=NULL, error_reason=NULL, updated_at=?
 WHERE account_id=? AND status='SCHEDULED' AND error_reason IS NOT NULL`, FormatTime(now), m.Account)
		return err
	})
}

// LoosenMetaChannel is called when the account of a platform changes. Videos already handed to the former account wait
// for the owner: nobody can tell them apart from posts that went online.
func (s *Store) LoosenMetaChannel(ctx context.Context, platform, reason string, now time.Time) (int, error) {
	if err := s.SetRuntimeState(ctx, metaChannelKey(platform), "{}", now); err != nil {
		return 0, err
	}
	stopped := 0
	err := s.WithWriteTx(ctx, func(c *sql.Conn) error {
		res, err := c.ExecContext(ctx, `UPDATE publications SET status='ACTION_REQUIRED', error_code='NEEDS_HUMAN', error_reason=?,
 worker_boot_id=NULL, locked_at=NULL, next_retry_at=NULL, updated_at=?
 WHERE status='PUBLISHING' AND platform=? AND id IN (SELECT publication_id FROM meta_containers WHERE status='IN_PROGRESS')`, reason, FormatTime(now), platform)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		stopped = int(n)
		return err
	})
	return stopped, err
}

// HoldMeta leaves a post in the queue with the reason why it was not sent.
func (s *Store) HoldMeta(ctx context.Context, pubID, reason string, until, now time.Time) error {
	return s.WithWriteTx(ctx, func(c *sql.Conn) error {
		_, err := c.ExecContext(ctx, `UPDATE publications SET error_reason=?, next_retry_at=?, updated_at=? WHERE id=? AND status='SCHEDULED'`,
			reason, FormatTime(until), FormatTime(now), pubID)
		return err
	})
}

// MetaDesk is what the owner sees next to the connected account.
type MetaDesk struct {
	ID         string `json:"id"`
	Handle     string `json:"handle"`
	Brand      string `json:"brand"`
	Visibility string `json:"visibility"`
	Waiting    int    `json:"waiting"` // posts in the queue of the channel
}

// OfficialChannel returns the channel that publishes through the official service of a platform.
func (s *Store) OfficialChannel(ctx context.Context, platform string) (MetaDesk, bool, error) {
	var d MetaDesk
	err := s.reader.QueryRowContext(ctx, `SELECT a.id, a.handle, b.name, a.default_visibility,
 (SELECT count(*) FROM publications p WHERE p.account_id=a.id AND p.status='SCHEDULED')
 FROM platform_accounts a JOIN brands b ON b.id=a.brand_id
 WHERE a.execution_mode='official_api' AND a.platform=? AND a.account_status!='BANNED' ORDER BY a.created_at LIMIT 1`, platform).
		Scan(&d.ID, &d.Handle, &d.Brand, &d.Visibility, &d.Waiting)
	if errors.Is(err, sql.ErrNoRows) {
		return d, false, nil
	}
	return d, err == nil, err
}
