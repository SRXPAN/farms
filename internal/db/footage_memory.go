package db

import (
	"context"
	"database/sql"
	"time"
)

// KnownFootage lists every video already downloaded for a topic, including those whose shots were
// deleted or that gave no usable plan.
func (s *Store) KnownFootage(ctx context.Context, topicID string) ([]string, error) {
	rows, err := s.reader.QueryContext(ctx, "SELECT source_url FROM topic_footage WHERE topic_id=? ORDER BY created_at,source_url", topicID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var url string
		if err := rows.Scan(&url); err != nil {
			return nil, err
		}
		out = append(out, url)
	}
	return out, rows.Err()
}

// RememberFootage records one finished search: the downloaded videos and the next search round.
func (s *Store) RememberFootage(ctx context.Context, topicID string, urls []string, now time.Time) error {
	return s.WithWriteTx(ctx, func(c *sql.Conn) error {
		for _, url := range urls {
			if _, err := c.ExecContext(ctx, "INSERT INTO topic_footage(topic_id,source_url,created_at) VALUES(?,?,?) ON CONFLICT DO NOTHING",
				topicID, url, FormatTime(now)); err != nil {
				return err
			}
		}
		_, err := c.ExecContext(ctx, "UPDATE topics SET scout_round=scout_round+1 WHERE id=?", topicID)
		return err
	})
}

// ShotStock counts the clean shots of a topic and those that never appeared in a video.
func (s *Store) ShotStock(ctx context.Context, topicID string) (clean, fresh int, err error) {
	err = s.reader.QueryRowContext(ctx, "SELECT count(*),coalesce(sum(usage_count=0),0) FROM topic_shots WHERE topic_id=? AND is_clean=1", topicID).
		Scan(&clean, &fresh)
	return clean, fresh, err
}
