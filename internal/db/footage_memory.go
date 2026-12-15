package db

import (
	"context"
	"database/sql"
	"strings"
	"time"
)

// KnownFootage lists every video already downloaded for a topic, including those whose shots were
// deleted or that gave no usable plan.
func (s *Store) KnownFootage(ctx context.Context, topicID string) ([]string, error) {
	rows, err := s.reader.QueryContext(ctx, `SELECT source_url FROM topic_footage WHERE topic_id=? UNION SELECT f.source_url FROM footage_memory f JOIN topics t ON t.id=? WHERE t.share_footage=0 AND f.brand_id!=t.brand_id ORDER BY source_url`, topicID, topicID)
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
			if err := ownFootage(ctx, c, topicID, url); err != nil {
				return err
			}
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
	err = s.reader.QueryRowContext(ctx, "SELECT count(*),coalesce(sum(uses=0),0) FROM editorial_pool WHERE topic_id=? AND uses<3", topicID).
		Scan(&clean, &fresh)
	return clean, fresh, err
}

func footageKey(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	platform, id, _, err := ParseSourceURL(raw)
	if err != nil {
		return "raw:" + shortHashHex(raw, 24)
	}
	return platform + ":" + id
}

func ownFootage(ctx context.Context, c *sql.Conn, topic, raw string) error {
	key := footageKey(raw)
	if key == "" {
		return nil
	}
	_, err := c.ExecContext(ctx, `INSERT INTO footage_memory(source_key,source_url,brand_id)
 SELECT ?,?,brand_id FROM topics WHERE id=? ON CONFLICT(source_key) DO NOTHING`, key, raw, topic)
	return err
}

// Prefer a brand that has already used the video. Ties are deterministic.
func backfillFootage(ctx context.Context, c *sql.Conn) error {
	rows, err := c.QueryContext(ctx, `SELECT topic_id,source_url,max(used),min(created_at) FROM (
 SELECT topic_id,source_url,usage_count>0 used,created_at FROM topic_shots
 UNION ALL SELECT topic_id,source_url,0,created_at FROM topic_footage)
 GROUP BY topic_id,source_url ORDER BY 3 DESC,4,1`)
	if err != nil {
		return err
	}
	defer rows.Close()
	var refs [][2]string
	for rows.Next() {
		var pair [2]string
		var used int
		var ts string
		if err := rows.Scan(&pair[0], &pair[1], &used, &ts); err != nil {
			return err
		}
		refs = append(refs, pair)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, r := range refs {
		if err := ownFootage(ctx, c, r[0], r[1]); err != nil {
			return err
		}
		if _, err := c.ExecContext(ctx, "UPDATE topic_shots SET source_key=? WHERE topic_id=? AND source_url=?", footageKey(r[1]), r[0], r[1]); err != nil {
			return err
		}
	}
	return nil
}
