package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

// ShotTextHint is a local suggestion only. Boxes are from the middle still,
// scaled to [0,1000] per axis. A nil hint must never be shown as "clear".
type ShotTextHint struct {
	Label  string   `json:"label"`
	Frames int      `json:"frames"`
	Hits   int      `json:"hits"`
	Boxes  [][4]int `json:"boxes"`
}

func (h *ShotTextHint) Valid() bool {
	if h == nil || h.Frames < 1 || h.Frames > 3 || h.Hits < 0 || h.Hits > h.Frames || len(h.Boxes) > 12 {
		return false
	}
	switch h.Label {
	case "clear":
		if h.Hits != 0 || len(h.Boxes) > 0 {
			return false
		}
	case "captions", "hud":
		if h.Hits < 2 {
			return false
		}
	case "text":
		if h.Hits < 1 {
			return false
		}
	case "duplicate":
		if h.Hits < 0 {
			return false
		}
	default:
		return false
	}
	for _, b := range h.Boxes {
		if b[0] < 0 || b[1] < 0 || b[2] > 1000 || b[3] > 1000 || b[2] <= b[0] || b[3] <= b[1] {
			return false
		}
	}
	return true
}

func (h *ShotTextHint) encoded() any {
	if !h.Valid() {
		return nil
	}
	raw, _ := json.Marshal(h)
	return string(raw)
}

func scanShotHint(raw string) *ShotTextHint {
	var hint ShotTextHint
	if raw == "" || json.Unmarshal([]byte(raw), &hint) != nil || !hint.Valid() {
		return nil
	}
	return &hint
}

// SaveShotTextHints updates only the selected topic, never Vision tags, clean flags
// or human overrides. An outdated inspection cannot update a replacement image.
func (s *Store) SaveShotTextHints(ctx context.Context, topic string, expected map[string]string, hints map[string]*ShotTextHint) (int, error) {
	return s.saveShotTextHints(ctx, topic, expected, hints, false)
}

// SaveShotTextHintsOverwrite refreshes text_hint_json even when a previous scan cached 0/3.
func (s *Store) SaveShotTextHintsOverwrite(ctx context.Context, topic string, expected map[string]string, hints map[string]*ShotTextHint) (int, error) {
	return s.saveShotTextHints(ctx, topic, expected, hints, true)
}

func (s *Store) saveShotTextHints(ctx context.Context, topic string, expected map[string]string, hints map[string]*ShotTextHint, overwrite bool) (int, error) {
	saved := 0
	query := `UPDATE topic_shots SET text_hint_json=? WHERE id=? AND topic_id=? AND thumb_path=?`
	if !overwrite {
		query += ` AND text_hint_json IS NULL`
	}
	err := s.WithWriteTx(ctx, func(c *sql.Conn) error {
		for id, h := range hints {
			path, ok := expected[id]
			if !ok || path == "" || !h.Valid() {
				return errors.New("некоректний результат перевірки написів")
			}
			res, err := c.ExecContext(ctx, query, h.encoded(), id, topic, path)
			if err != nil {
				return err
			}
			n, err := res.RowsAffected()
			if err != nil {
				return err
			}
			saved += int(n)
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return saved, nil
}
