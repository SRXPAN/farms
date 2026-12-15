package db

import (
	"context"
	"database/sql"
	"time"
)

// Recheck the revision, publication boundary and shot verdicts in one writer transaction.
func (s *Store) SaveStoryboard(ctx context.Context, before Variant, topic string, ids []string, script, summary string, now time.Time) error {
	return s.WithWriteTx(ctx, func(c *sql.Conn) error {
		for _, id := range ids {
			var found string
			if err := c.QueryRowContext(ctx, "SELECT id FROM topic_shots WHERE id=? AND topic_id=? AND is_clean=1", id, topic).Scan(&found); err != nil {
				return err
			}
		}
		var updated string
		err := c.QueryRowContext(ctx, `UPDATE variants SET script_json=?,status='MUTATED',storyboard_hold=0,
 video_path=NULL,cover_path=NULL,duration_sec=NULL,tts_duration_sec=NULL,qc_status='PENDING',qc_report='{}',render_manifest='{}',
 next_retry_at=NULL,retry_count=0,error_code=NULL,error_reason=NULL,updated_at=?
 WHERE id=? AND status=? AND status IN ('MUTATED','REVIEW_BUFFER','READY')
 AND recipe_id='topic_autopilot' AND updated_at=? AND script_json=?
 AND NOT EXISTS(SELECT 1 FROM publications WHERE variant_id=variants.id AND status!='SUPERSEDED')
 RETURNING id`, script, FormatTime(now), before.ID, before.Status, before.UpdatedAt, before.ScriptJSON).Scan(&updated)
		if err != nil {
			return err
		}
		_, err = c.ExecContext(ctx, "UPDATE topic_angles SET hook_summary=? WHERE topic_id=? AND variant_id=?", summary, topic, updated)
		return err
	})
}

func (s *Store) StoryDrafts(ctx context.Context) (map[string][]string, error) {
	rows, err := s.reader.QueryContext(ctx, `SELECT s.external_id,v.id FROM variants v
 JOIN source_clips c ON c.id=v.clip_id JOIN sources s ON s.id=c.source_id
 WHERE v.storyboard_hold=1 AND s.origin_platform='topic' ORDER BY v.created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	drafts := map[string][]string{}
	for rows.Next() {
		var topic, id string
		if err := rows.Scan(&topic, &id); err != nil {
			return nil, err
		}
		drafts[topic] = append(drafts[topic], id)
	}
	return drafts, rows.Err()
}
