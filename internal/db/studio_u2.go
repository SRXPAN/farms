package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"farms/internal/models"
)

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
			var usable bool
			if err := conn.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM editorial_pool WHERE id=? AND uses<3)`, shotID).Scan(&usable); err != nil {
				return err
			}
			if !usable {
				return errors.New("оберіть чистий шот із вільним лімітом")
			}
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

// IllustrationSource marks a picture the owner has added as an illustration of a scene.
const IllustrationSource = "local://illustration"

// InsertUploadedTopicShot registers a user-uploaded MP4 shot marked clean and manual.
func (s *Store) InsertUploadedTopicShot(ctx context.Context, sh TopicShot, now time.Time, art ...Picture) (TopicShot, error) {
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
 duration_ms, visual_tags, is_clean, manual, usage_count, dhash, phash, pin_hook, created_at, text_hint_json, sha256)
 VALUES(?,?,?,?,?,?,?,?,1,1,0,?,?,0,?,?,?)`,
			sh.ID, sh.TopicID, sh.SourceURL, sh.SourceTitle, sh.FilePath, sh.ThumbPath,
			sh.DurationMs, string(tagsRaw), sh.DHash, sh.PHash, ts, sh.TextHint.encoded(), sh.SHA256)
		if err == nil && len(art) > 0 {
			return linkPicture(ctx, conn, sh, art[0], ts)
		}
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
