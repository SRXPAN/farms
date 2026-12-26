package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"time"
)

// SourceSettings say how a brand checks its feeds and donors and which donor videos it takes.
// A nil value was never chosen: the interval of every feed and the limit of .env stay in force.
type SourceSettings struct {
	PollEveryMin   *int `json:"poll_every_min"` // 0 = only by hand
	MaxDonorMin    *int `json:"max_donor_min"`  // 0 = no limit
	AutoProcessNew bool `json:"auto_process_new"`
}

// The choices of the studio. They mirror the CHECK constraints of 0033_source_settings.sql.
var (
	SourcePollChoices  = []int{0, 180, 360, 1440}
	SourceLimitChoices = []int{0, 15, 30, 60}
)

func (v SourceSettings) Validate() error {
	if v.PollEveryMin != nil && !slices.Contains(SourcePollChoices, *v.PollEveryMin) {
		return errors.New("перевірка стрічок: вручну, кожні 3 год, 6 год або щодня")
	}
	if v.MaxDonorMin != nil && !slices.Contains(SourceLimitChoices, *v.MaxDonorMin) {
		return errors.New("тривалість відео-донора: 15, 30, 60 хв або без обмежень")
	}
	return nil
}

func (s *Store) GetSourceSettings(ctx context.Context, brandID string) (SourceSettings, error) {
	return readSourceSettings(ctx, s.reader, brandID)
}

func readSourceSettings(ctx context.Context, r studioReader, brandID string) (SourceSettings, error) {
	out := SourceSettings{AutoProcessNew: true}
	err := r.QueryRowContext(ctx, `SELECT poll_every_min, max_donor_min, auto_process_new FROM source_settings WHERE brand_id=?`, brandID).
		Scan(&out.PollEveryMin, &out.MaxDonorMin, &out.AutoProcessNew)
	if errors.Is(err, sql.ErrNoRows) {
		return out, nil
	}
	return out, err
}

// patchSourceSettings merges a partial JSON object into the stored row inside the writer transaction.
func patchSourceSettings(ctx context.Context, c *sql.Conn, brandID string, raw json.RawMessage, now time.Time) error {
	cur, err := readSourceSettings(ctx, c, brandID)
	if err != nil {
		return err
	}
	if json.Unmarshal(raw, &cur) != nil {
		return errors.New("некоректні налаштування джерел")
	}
	if err := cur.Validate(); err != nil {
		return err
	}
	if err := mustExist(ctx, c, "brands", brandID, "бренд не знайдено"); err != nil {
		return err
	}
	_, err = c.ExecContext(ctx, `INSERT INTO source_settings(brand_id, poll_every_min, max_donor_min, auto_process_new, updated_at)
 VALUES(?,?,?,?,?) ON CONFLICT(brand_id) DO UPDATE SET poll_every_min=excluded.poll_every_min,
 max_donor_min=excluded.max_donor_min, auto_process_new=excluded.auto_process_new, updated_at=excluded.updated_at`,
		brandID, cur.PollEveryMin, cur.MaxDonorMin, boolInt(cur.AutoProcessNew), FormatTime(now))
	return err
}

// DonorLimit returns the longest donor video, in minutes, that at least one receiving brand accepts.
// 0 means no limit. A donor channel feeds its subscribers, a link added by hand feeds every active
// brand. fallback is the limit of .env for brands that never chose their own.
func (s *Store) DonorLimit(ctx context.Context, sourceID string, fallback int) (int, error) {
	rows, err := s.reader.QueryContext(ctx, `SELECT coalesce(ss.max_donor_min, ?1) FROM brands b
 LEFT JOIN source_settings ss ON ss.brand_id=b.id WHERE b.status='ACTIVE' AND (
 EXISTS(SELECT 1 FROM sources s WHERE s.id=?2 AND s.channel_scoped=0)
 OR EXISTS(SELECT 1 FROM subscribed_sources a WHERE a.source_id=?2 AND a.brand_id=b.id))`, fallback, sourceID)
	if err != nil {
		return fallback, err
	}
	defer rows.Close()
	limit := -1
	for rows.Next() {
		var v int
		if err := rows.Scan(&v); err != nil {
			return fallback, err
		}
		if v == 0 {
			return 0, nil
		}
		limit = max(limit, v)
	}
	if err := rows.Err(); err != nil || limit < 0 {
		return fallback, err
	}
	return limit, nil
}
