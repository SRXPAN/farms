package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// TopicShot is one reusable clean 2–5 s plan cut from scouted footage (no audio).
type TopicShot struct {
	ID          string   `json:"id"`
	TopicID     string   `json:"topic_id"`
	SourceURL   string   `json:"source_url"`
	SourceTitle string   `json:"source_title"`
	FilePath    string   `json:"file_path"`
	ThumbPath   string   `json:"thumb_path"`
	DurationMs  int64    `json:"duration_ms"`
	VisualTags  []string `json:"visual_tags"`
	IsClean     *bool    `json:"is_clean"` // nil = not tagged yet
	Manual      bool     `json:"manual"`   // verdict set by a human in the gallery
	LastUsedAt  string   `json:"last_used_at"`
	UsageCount  int      `json:"usage_count"`
	CreatedAt   string   `json:"created_at"`
}

// ShotVerdict is a Vision tagging result for one shot.
type ShotVerdict struct {
	ShotID  string
	Tags    []string
	IsClean bool
}

// InsertTopicShots stores newly cut shots (idempotent on topic_id+file_path) and returns them with IDs.
func (s *Store) InsertTopicShots(ctx context.Context, topicID string, shots []TopicShot, now time.Time) ([]TopicShot, error) {
	ts := FormatTime(now)
	out := make([]TopicShot, 0, len(shots))
	err := s.WithWriteTx(ctx, func(conn *sql.Conn) error {
		for _, sh := range shots {
			sh.TopicID = topicID
			sh.ID = "shot_" + shortHashHex(topicID+":"+sh.FilePath, 12)
			sh.CreatedAt = ts
			if _, err := conn.ExecContext(ctx, `
INSERT INTO topic_shots(id, topic_id, source_url, source_title, file_path, thumb_path, duration_ms, created_at)
VALUES(?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(topic_id, file_path) DO NOTHING`, sh.ID, topicID, sh.SourceURL, sh.SourceTitle, sh.FilePath, sh.ThumbPath, sh.DurationMs, ts); err != nil {
				return err
			}
			out = append(out, sh)
		}
		return nil
	})
	return out, err
}

const shotSelect = `
SELECT id, topic_id, source_url, source_title, file_path, thumb_path, duration_ms, visual_tags, is_clean, manual,
       COALESCE(last_used_at, ''), usage_count, created_at
FROM topic_shots`

func scanShot(r rowScanner) (TopicShot, error) {
	var sh TopicShot
	var tags string
	var clean sql.NullInt64
	var manual int
	err := r.Scan(&sh.ID, &sh.TopicID, &sh.SourceURL, &sh.SourceTitle, &sh.FilePath, &sh.ThumbPath, &sh.DurationMs,
		&tags, &clean, &manual, &sh.LastUsedAt, &sh.UsageCount, &sh.CreatedAt)
	if err != nil {
		return sh, err
	}
	_ = json.Unmarshal([]byte(tags), &sh.VisualTags)
	if clean.Valid {
		v := clean.Int64 == 1
		sh.IsClean = &v
	}
	sh.Manual = manual == 1
	return sh, nil
}

func (s *Store) queryShots(ctx context.Context, where string, args ...any) ([]TopicShot, error) {
	rows, err := s.reader.QueryContext(ctx, shotSelect+" "+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []TopicShot
	for rows.Next() {
		sh, sErr := scanShot(rows)
		if sErr != nil {
			return nil, sErr
		}
		out = append(out, sh)
	}
	return out, rows.Err()
}

// ListTopicShots returns every shot of a topic in cut order.
func (s *Store) ListTopicShots(ctx context.Context, topicID string) ([]TopicShot, error) {
	return s.queryShots(ctx, "WHERE topic_id = ? ORDER BY created_at ASC, file_path ASC", topicID)
}

// ListCleanTopicShots returns shots usable in storyboards: clean, least used first.
func (s *Store) ListCleanTopicShots(ctx context.Context, topicID string) ([]TopicShot, error) {
	return s.queryShots(ctx, "WHERE topic_id = ? AND is_clean = 1 ORDER BY usage_count ASC, COALESCE(last_used_at, '') ASC, file_path ASC", topicID)
}

// GetTopicShot returns one shot.
func (s *Store) GetTopicShot(ctx context.Context, id string) (TopicShot, error) {
	sh, err := scanShot(s.reader.QueryRowContext(ctx, shotSelect+" WHERE id = ?", id))
	if errors.Is(err, sql.ErrNoRows) {
		return sh, fmt.Errorf("шот %s не знайдено", id)
	}
	return sh, err
}

// ApplyShotVerdicts stores Vision tags; shots with a manual (human) verdict keep that verdict.
func (s *Store) ApplyShotVerdicts(ctx context.Context, verdicts []ShotVerdict) error {
	return s.WithWriteTx(ctx, func(conn *sql.Conn) error {
		for _, v := range verdicts {
			tags, _ := json.Marshal(v.Tags)
			clean := 0
			if v.IsClean {
				clean = 1
			}
			if _, err := conn.ExecContext(ctx, `
UPDATE topic_shots SET visual_tags = ?, is_clean = CASE WHEN manual = 1 THEN is_clean ELSE ? END WHERE id = ?`,
				string(tags), clean, v.ShotID); err != nil {
				return err
			}
		}
		return nil
	})
}

// MarkTopicShot sets a human verdict (good/bad) that Vision re-tagging never overrides.
func (s *Store) MarkTopicShot(ctx context.Context, id string, clean bool) error {
	v := 0
	if clean {
		v = 1
	}
	return s.WithWriteTx(ctx, func(conn *sql.Conn) error {
		res, err := conn.ExecContext(ctx, "UPDATE topic_shots SET is_clean = ?, manual = 1 WHERE id = ?", v, id)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n != 1 {
			return fmt.Errorf("шот %s не знайдено", id)
		}
		return nil
	})
}

// DeleteTopicShot removes a shot row and returns it so the caller can delete its files.
func (s *Store) DeleteTopicShot(ctx context.Context, id string) (TopicShot, error) {
	sh, err := s.GetTopicShot(ctx, id)
	if err != nil {
		return sh, err
	}
	err = s.WithWriteTx(ctx, func(conn *sql.Conn) error {
		_, dErr := conn.ExecContext(ctx, "DELETE FROM topic_shots WHERE id = ?", id)
		return dErr
	})
	return sh, err
}

// TouchTopicShots bumps usage counters for shots placed into a rendered video.
func (s *Store) TouchTopicShots(ctx context.Context, ids []string, now time.Time) error {
	if len(ids) == 0 {
		return nil
	}
	ts := FormatTime(now)
	return s.WithWriteTx(ctx, func(conn *sql.Conn) error {
		for _, id := range ids {
			if _, err := conn.ExecContext(ctx,
				"UPDATE topic_shots SET usage_count = usage_count + 1, last_used_at = ? WHERE id = ?", ts, strings.TrimSpace(id)); err != nil {
				return err
			}
		}
		return nil
	})
}
