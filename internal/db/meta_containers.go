package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// MetaContainer tracks one Meta Graph API (Instagram Reels / Threads) media container.
type MetaContainer struct {
	PublicationID string
	ContainerID   string
	Status        string
	CreatedAt     string
	UpdatedAt     string
}

// GetMetaContainer loads an existing Meta container for publicationID, if created.
func (s *Store) GetMetaContainer(ctx context.Context, publicationID string) (MetaContainer, bool, error) {
	var mc MetaContainer
	err := s.reader.QueryRowContext(ctx,
		`SELECT publication_id, container_id, status, created_at, updated_at FROM meta_containers WHERE publication_id=?`,
		publicationID).Scan(&mc.PublicationID, &mc.ContainerID, &mc.Status, &mc.CreatedAt, &mc.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return MetaContainer{}, false, nil
	}
	return mc, err == nil, err
}

// SaveMetaContainer stores a newly created container and schedules polling via next_retry_at.
func (s *Store) SaveMetaContainer(ctx context.Context, pubID, containerID, status string, pollAt, now time.Time) error {
	return s.saveMetaContainer(ctx, pubID, containerID, status, pollAt, now, "")
}

// StartMetaContainer claims a planned post for the container that was just made. The upload takes minutes: a post that was
// moved, taken out or given another text meanwhile keeps the new plan, and its container is never published.
func (s *Store) StartMetaContainer(ctx context.Context, p Publication, containerID string, pollAt, now time.Time) error {
	return s.saveMetaContainer(ctx, p.ID, containerID, "IN_PROGRESS", pollAt, now, " AND status='SCHEDULED' AND scheduled_at=? AND caption_text=?", p.ScheduledAt, p.CaptionText)
}

func (s *Store) saveMetaContainer(ctx context.Context, pubID, containerID, status string, pollAt, now time.Time, plan string, args ...any) error {
	ts := FormatTime(now)
	next := FormatTime(pollAt)
	return s.WithWriteTx(ctx, func(c *sql.Conn) error {
		container, err := c.ExecContext(ctx, `
INSERT INTO meta_containers(publication_id, container_id, status, created_at, updated_at)
VALUES(?, ?, ?, ?, ?)
ON CONFLICT(publication_id) DO UPDATE SET
	container_id=excluded.container_id,
	status=excluded.status,
	updated_at=excluded.updated_at
WHERE meta_containers.container_id=excluded.container_id AND meta_containers.status='IN_PROGRESS'`,
			pubID, containerID, status, ts, ts)
		if err = affected(container, err, "контейнер Meta вже змінено"); err != nil {
			return err
		}
		res, err := c.ExecContext(ctx, `
UPDATE publications
SET status='PUBLISHING', commit_point_reached=1, studio_visibility='public',
    next_retry_at=?, error_code=NULL, error_reason=NULL, updated_at=?
WHERE id=? AND status IN ('SCHEDULED','PUBLISHING')
 AND (studio_visibility IS NULL OR studio_visibility='public')`+plan, append([]any{next, ts, pubID}, args...)...)
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil || n != 1 {
			return errors.Join(err, ErrPlanChanged)
		}
		return nil
	})
}

// BeginMetaSubmit persists the transition out of polling BEFORE the irreversible
// publish request. A crash or lost reply from this point needs human verification.
func (s *Store) BeginMetaSubmit(ctx context.Context, pubID, containerID string, now time.Time) error {
	return s.WithWriteTx(ctx, func(c *sql.Conn) error {
		var got string
		return c.QueryRowContext(ctx, `UPDATE meta_containers SET status='FINISHED', updated_at=?
 WHERE publication_id=? AND container_id=? AND status='IN_PROGRESS'
 AND EXISTS(SELECT 1 FROM publications p WHERE p.id=meta_containers.publication_id
  AND p.status='PUBLISHING' AND p.commit_point_reached=1) RETURNING publication_id`,
			FormatTime(now), pubID, containerID).Scan(&got)
	})
}

// FinishMetaPublication records the final Meta Graph API outcome (PUBLISHED or ACTION_REQUIRED).
func (s *Store) FinishMetaPublication(ctx context.Context, pubID, externalID, containerStatus, state, reason string, now time.Time) error {
	ts := FormatTime(now)
	return s.WithWriteTx(ctx, func(c *sql.Conn) error {
		container, err := c.ExecContext(ctx,
			`UPDATE meta_containers SET status=?, updated_at=? WHERE publication_id=?`,
			containerStatus, ts, pubID)
		if err = affected(container, err, "контейнер Meta відсутній"); err != nil {
			return err
		}
		switch state {
		case "PUBLISHED":
			res, err := c.ExecContext(ctx, `
UPDATE publications
SET status='PUBLISHED', studio_visibility='public', external_post_id=NULLIF(?,''), published_at=?,
    error_code=NULL, error_reason=NULL, worker_boot_id=NULL, locked_at=NULL, next_retry_at=NULL, updated_at=?
WHERE id=? AND status='PUBLISHING' AND commit_point_reached=1`, strings.TrimSpace(externalID), ts, ts, pubID)
			return affected(res, err, "слот Meta вже недоступний")
		case "ACTION_REQUIRED":
			res, err := c.ExecContext(ctx, `
UPDATE publications
SET status='ACTION_REQUIRED', error_code='NEEDS_HUMAN', error_reason=?,
    worker_boot_id=NULL, locked_at=NULL, next_retry_at=NULL, updated_at=?
WHERE id=? AND status='PUBLISHING' AND commit_point_reached=1`, strings.TrimSpace(reason), ts, pubID)
			return affected(res, err, "слот Meta вже недоступний")
		default:
			return fmt.Errorf("invalid meta outcome %q", state)
		}
	})
}
