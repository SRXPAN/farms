package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

// EditorRules are the permissions of the owner about the content (0039).
type EditorRules struct {
	Auto     bool `json:"auto_editor"`  // the farm may approve a video whose content was checked
	Feedback bool `json:"use_feedback"` // results of published videos are shown to the script writer
}

// GetEditorRules returns the saved rules. A brand without settings approves nothing by itself.
func (s *Store) GetEditorRules(ctx context.Context, brandID string) (EditorRules, error) {
	return readEditor(ctx, s.reader, brandID)
}

func readEditor(ctx context.Context, r rowReader, brandID string) (EditorRules, error) {
	out := EditorRules{Feedback: true}
	err := r.QueryRowContext(ctx, "SELECT auto_editor,use_feedback FROM studio_brand_settings WHERE brand_id=?", brandID).Scan(&out.Auto, &out.Feedback)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return out, err
}

func patchEditor(ctx context.Context, c *sql.Conn, brandID string, patch json.RawMessage, now time.Time) error {
	v, err := readEditor(ctx, c, brandID)
	if err != nil {
		return err
	}
	if json.Unmarshal(patch, &v) != nil {
		return errors.New("перемикачі мають бути true або false")
	}
	if err := ensureStudio(ctx, c, brandID, now); err != nil {
		return err
	}
	_, err = c.ExecContext(ctx, "UPDATE studio_brand_settings SET auto_editor=?,use_feedback=?,updated_at=? WHERE brand_id=?", v.Auto, v.Feedback, FormatTime(now), brandID)
	return err
}

// ensureStudio writes the defaults of a brand that has never opened a studio.
func ensureStudio(ctx context.Context, c *sql.Conn, brandID string, now time.Time) error {
	var one int
	err := c.QueryRowContext(ctx, `SELECT 1 FROM studio_brand_settings WHERE brand_id=?`, brandID).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		err = writeStudio(ctx, c, brandID, DefaultStudioBrand(), now)
	}
	return err
}
