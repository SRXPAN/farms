package db

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// SaveScenePicks records the shots a render has added to its scenes. The text and the main shots are the
// same, so the variant keeps its state.
func (s *Store) SaveScenePicks(ctx context.Context, id, before, script string) error {
	return s.updateVariantStep(ctx, "UPDATE variants SET script_json=? WHERE id=? AND script_json=? AND status='RENDERING' RETURNING id", script, id, before)
}

// ParkVideo gives a video that lacks footage back to its author with the reason. The text and the voice stay.
func (s *Store) ParkVideo(ctx context.Context, id, script, reason string, now time.Time) error {
	return s.WithWriteTx(ctx, func(c *sql.Conn) error {
		if err := stillMine(ctx, c, TableVariants, id); err != nil {
			return err
		}
		var saved string
		if err := c.QueryRowContext(ctx, `UPDATE variants SET status='MUTATED',storyboard_hold=1,script_json=?,error_reason=?,error_code=NULL,
 worker_boot_id=NULL,locked_at=NULL,next_retry_at=NULL,updated_at=? WHERE id=? AND status='RENDERING' RETURNING id`,
			script, reason, FormatTime(now), id).Scan(&saved); err != nil {
			return err
		}
		_, err := c.ExecContext(ctx, `DELETE FROM shot_slots WHERE variant_id=? AND rendered=0
 AND shot_id NOT IN (SELECT value FROM json_each(?,'$.shot_ids'))`, id, script)
		return err
	})
}

// NewestStory returns the ID and the script of the last text of a topic that is not published yet.
func (s *Store) NewestStory(ctx context.Context, topicID string) (id, script string, err error) {
	err = s.reader.QueryRowContext(ctx, `SELECT v.id,v.script_json FROM variants v JOIN source_clips c ON c.id=v.clip_id
 WHERE c.source_id=? AND v.status IN ('MUTATED','RENDERING','RENDERED','VALIDATING','REVIEW_BUFFER') AND coalesce(json_extract(v.script_json,'$.genre'),'')!=''
 ORDER BY v.created_at DESC,v.id DESC LIMIT 1`, TopicSourceID(topicID)).Scan(&id, &script)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", nil
	}
	return id, script, err
}
