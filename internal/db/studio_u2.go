package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"farms/internal/models"
)

// RetryFailedSources resets failed/quarantined donor sources back to PENDING.
func (s *Store) RetryFailedSources(ctx context.Context, now time.Time) (int64, error) {
	ts := FormatTime(now)
	var changed int64
	err := s.WithWriteTx(ctx, func(conn *sql.Conn) error {
		res, err := conn.ExecContext(ctx, `UPDATE sources
 SET status='PENDING', retry_count=0, error_code='', error_reason='', next_retry_at=NULL, locked_at=NULL, updated_at=?
 WHERE origin_platform != ? AND status IN ('FAILED', 'QUARANTINE')`, ts, TopicOrigin)
		if err != nil {
			return err
		}
		changed, err = res.RowsAffected()
		return err
	})
	return changed, err
}

// DeleteFailedSources deletes failed/quarantined donor sources that have no clips or variants.
func (s *Store) DeleteFailedSources(ctx context.Context) (int64, error) {
	var removed int64
	err := s.WithWriteTx(ctx, func(conn *sql.Conn) error {
		res, err := conn.ExecContext(ctx, `DELETE FROM sources
 WHERE origin_platform != ? AND status IN ('FAILED', 'QUARANTINE')
 AND NOT EXISTS (SELECT 1 FROM source_clips c WHERE c.source_id = sources.id)`, TopicOrigin)
		if err != nil {
			return err
		}
		removed, err = res.RowsAffected()
		return err
	})
	return removed, err
}

// ShotPinMap returns shot_id -> pinned boolean for one topic.
func (s *Store) ShotPinMap(ctx context.Context, topicID string) (map[string]bool, error) {
	rows, err := s.reader.QueryContext(ctx, `SELECT id, pin_hook FROM topic_shots WHERE topic_id=?`, topicID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var id string
		var pin int
		if err := rows.Scan(&id, &pin); err != nil {
			return nil, err
		}
		if pin == 1 {
			out[id] = true
		}
	}
	return out, rows.Err()
}

// PinTopicShot pins one shot as hook opener (clearing other pins in the same topic) or unpins it.
func (s *Store) PinTopicShot(ctx context.Context, shotID string, pinned bool) error {
	if !models.IsValidSafeID(shotID) {
		return errors.New("некоректний ідентифікатор шоту")
	}
	return s.WithWriteTx(ctx, func(conn *sql.Conn) error {
		var topicID string
		err := conn.QueryRowContext(ctx, `SELECT topic_id FROM topic_shots WHERE id=?`, shotID).Scan(&topicID)
		if errors.Is(err, sql.ErrNoRows) {
			return errors.New("шот не знайдено")
		}
		if err != nil {
			return err
		}
		if pinned {
			if _, err := conn.ExecContext(ctx, `UPDATE topic_shots SET pin_hook=0 WHERE topic_id=?`, topicID); err != nil {
				return err
			}
		}
		val := 0
		if pinned {
			val = 1
		}
		_, err = conn.ExecContext(ctx, `UPDATE topic_shots SET pin_hook=? WHERE id=?`, val, shotID)
		return err
	})
}

// InsertUploadedTopicShot registers a user-uploaded MP4 shot marked clean and manual.
func (s *Store) InsertUploadedTopicShot(ctx context.Context, sh TopicShot, now time.Time) (TopicShot, error) {
	if !models.IsValidSafeID(sh.TopicID) {
		return TopicShot{}, errors.New("некоректний ідентифікатор теми")
	}
	ts := FormatTime(now)
	sh.ID = "shot_" + shortHashHex(sh.TopicID+":"+sh.FilePath+":"+ts, 12)
	sh.CreatedAt = ts
	sh.Manual = true
	clean := true
	sh.IsClean = &clean
	if len(sh.VisualTags) == 0 {
		sh.VisualTags = []string{"uploaded"}
	}
	tagsRaw, _ := json.Marshal(sh.VisualTags)
	err := s.WithWriteTx(ctx, func(conn *sql.Conn) error {
		if err := mustExist(ctx, conn, "topics", sh.TopicID, "тему не знайдено"); err != nil {
			return err
		}
		_, err := conn.ExecContext(ctx, `INSERT INTO topic_shots(id, topic_id, source_url, source_title, file_path, thumb_path,
 duration_ms, visual_tags, is_clean, manual, usage_count, dhash, phash, pin_hook, created_at)
 VALUES(?,?,?,?,?,?,?,?,1,1,0,?,?,0,?)`,
			sh.ID, sh.TopicID, sh.SourceURL, sh.SourceTitle, sh.FilePath, sh.ThumbPath,
			sh.DurationMs, string(tagsRaw), sh.DHash, sh.PHash, ts)
		return err
	})
	return sh, err
}

// ScriptUsage is the token and cost snapshot of the latest storyboard generation call.
type ScriptUsage struct {
	Model        string `json:"model"`
	InputTokens  int    `json:"input_tokens"`
	OutputTokens int    `json:"output_tokens"`
	CostMicro    int64  `json:"cost_micro"`
	CreatedAt    string `json:"created_at"`
}

// LatestScriptUsage returns the most recent successful LLM usage record linked to the brand
// via usage_share (falling back to the latest global call when unattributed).
func (s *Store) LatestScriptUsage(ctx context.Context, brandID string) (*ScriptUsage, error) {
	if brandID == "" {
		return nil, nil
	}
	var u ScriptUsage
	err := s.reader.QueryRowContext(ctx, `SELECT u.model, u.input_tokens, u.output_tokens, COALESCE(u.cost_micro, 0), u.at
 FROM llm_usage u
 LEFT JOIN usage_share us ON us.usage_id = u.id
 LEFT JOIN platform_accounts a ON a.id = us.account_id
 WHERE u.success=1
 ORDER BY CASE WHEN a.brand_id=? THEN 0 ELSE 1 END, u.at DESC LIMIT 1`, brandID).
		Scan(&u.Model, &u.InputTokens, &u.OutputTokens, &u.CostMicro, &u.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &u, nil
}

// UpdateDraftScene edits narration and/or shot_id of one scene inside an editable variant storyboard.
// It resets QC status and render manifest so any edit goes through fresh validation.
func (s *Store) UpdateDraftScene(ctx context.Context, variantID string, idx int, narration, shotID string, now time.Time) error {
	if !models.IsValidSafeID(variantID) {
		return errors.New("некоректний ідентифікатор варіанта")
	}
	if idx < 0 {
		return errors.New("некоректний номер сцени")
	}
	if shotID != "" && !models.IsValidSafeID(shotID) {
		return errors.New("некоректний ідентифікатор шоту")
	}
	narration = strings.TrimSpace(narration)
	if len([]rune(narration)) > 600 {
		return errors.New("текст сцени занадто довгий")
	}
	return s.WithWriteTx(ctx, func(conn *sql.Conn) error {
		var status, raw string
		err := conn.QueryRowContext(ctx, `SELECT status, script_json FROM variants WHERE id=?`, variantID).Scan(&status, &raw)
		if errors.Is(err, sql.ErrNoRows) {
			return errors.New("варіант не знайдено")
		}
		if err != nil {
			return err
		}
		switch status {
		case "MUTATED", "REVIEW_BUFFER", "READY":
		default:
			return errors.New("цей статус варіанта не можна редагувати")
		}
		var doc map[string]any
		if err := json.Unmarshal([]byte(raw), &doc); err != nil {
			return errors.New("некоректний сценарій")
		}
		scenes, _ := doc["scenes"].([]any)
		if idx >= len(scenes) {
			return errors.New("сцену не знайдено")
		}
		scene, ok := scenes[idx].(map[string]any)
		if !ok {
			return errors.New("пошкоджений формат сцени")
		}
		if narration != "" {
			scene["narration"] = narration
		}
		if shotID != "" {
			ids, _ := doc["shot_ids"].([]any)
			for len(ids) <= idx {
				ids = append(ids, "")
			}
			ids[idx] = shotID
			doc["shot_ids"] = ids
		}
		encoded, err := json.Marshal(doc)
		if err != nil {
			return err
		}
		_, err = conn.ExecContext(ctx, `UPDATE variants SET script_json=?, qc_status='PENDING', qc_report='{}', render_manifest='{}', updated_at=? WHERE id=?`,
			string(encoded), FormatTime(now), variantID)
		return err
	})
}
