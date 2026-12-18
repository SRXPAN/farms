package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"farms/internal/models"
)

// StudioBrand holds the production settings a brand edits in the Node Studio. The zero row is
// DefaultStudioBrand: the values the pipeline used before the studio existed.
type StudioBrand struct {
	ShotMinMs      int    `json:"shot_min_ms"`
	ShotMaxMs      int    `json:"shot_max_ms"`
	HashDistance   int    `json:"hash_distance"`
	StockSearch    bool   `json:"stock_search"`
	ScriptEngine   string `json:"script_engine"`
	TTSEngine      string `json:"tts_engine"`
	VoiceRatePct   int    `json:"voice_rate_pct"`
	VADPauseMs     int    `json:"vad_pause_ms"`
	MusicVolumePct int    `json:"music_volume_pct"`
	Ducking        bool   `json:"ducking"`
	PreviewVideo   bool   `json:"preview_video"`
	PreviewVoice   bool   `json:"preview_voice"`
	SafeZone       string `json:"safe_zone"`
	UpdatedAt      string `json:"updated_at,omitempty"`
}

// Script and voice engines a brand may pin. Empty TTS engine and "auto" script engine follow .env.
var (
	ScriptEngines = []string{"auto", "local", "cloud"}
	TTSEngines    = []string{"", "edge", "kokoro", "piper"}
)

// DefaultStudioBrand returns the settings of a brand that never saved the studio.
func DefaultStudioBrand() StudioBrand {
	return StudioBrand{ShotMinMs: 2000, ShotMaxMs: 5000, HashDistance: MaxShotHammingDistance, StockSearch: true,
		ScriptEngine: "auto", VoiceRatePct: 0, VADPauseMs: 300, MusicVolumePct: 22, Ducking: true, PreviewVideo: true, PreviewVoice: true}
}

// Validate mirrors the CHECK constraints of 0017_node_studio.sql with readable messages.
func (s StudioBrand) Validate() error {
	switch {
	case s.ShotMinMs < 1000 || s.ShotMinMs > 4000:
		return errors.New("мінімальна довжина плану має бути від 1 до 4 с")
	case s.ShotMaxMs < 2000 || s.ShotMaxMs > 8000:
		return errors.New("максимальна довжина плану має бути від 2 до 8 с")
	case s.ShotMaxMs <= s.ShotMinMs:
		return errors.New("максимальна довжина плану має бути більшою за мінімальну")
	case s.HashDistance < 0 || s.HashDistance > 16:
		return errors.New("поріг схожості має бути від 0 до 16")
	case !slices.Contains(ScriptEngines, s.ScriptEngine):
		return fmt.Errorf("невідомий рушій сценарію %q", s.ScriptEngine)
	case !slices.Contains(TTSEngines, s.TTSEngine):
		return fmt.Errorf("невідомий рушій озвучки %q", s.TTSEngine)
	case s.VoiceRatePct < -20 || s.VoiceRatePct > 20:
		return errors.New("темп мовлення має бути від -20 до +20 %")
	case s.VADPauseMs < 200 || s.VADPauseMs > 500:
		return errors.New("поріг паузи має бути від 200 до 500 мс")
	case s.SafeZone != "" && s.SafeZone != "shorts" && s.SafeZone != "tiktok":
		return errors.New("невідома сітка перегляду")
	case s.MusicVolumePct < 0 || s.MusicVolumePct > 60:
		return errors.New("гучність музики має бути від 0 до 60 %")
	}
	return nil
}

// GetStudioBrand returns the saved settings or the defaults. An unknown brand gets the defaults too:
// the pipeline must keep working for rows created before the migration.
func (s *Store) GetStudioBrand(ctx context.Context, brandID string) (StudioBrand, error) {
	return readStudio(ctx, s.reader, brandID)
}

type studioReader interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func readStudio(ctx context.Context, reader studioReader, brandID string) (StudioBrand, error) {
	out := DefaultStudioBrand()
	var stock, duck int
	err := reader.QueryRowContext(ctx, `SELECT shot_min_ms, shot_max_ms, hash_distance, stock_search, script_engine,
 tts_engine, voice_rate_pct, vad_pause_ms, music_volume_pct, ducking, preview_video, preview_voice, safe_zone, updated_at FROM studio_brand_settings WHERE brand_id=?`, brandID).
		Scan(&out.ShotMinMs, &out.ShotMaxMs, &out.HashDistance, &stock, &out.ScriptEngine, &out.TTSEngine,
			&out.VoiceRatePct, &out.VADPauseMs, &out.MusicVolumePct, &duck, &out.PreviewVideo, &out.PreviewVoice, &out.SafeZone, &out.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return DefaultStudioBrand(), nil
	}
	if err != nil {
		return DefaultStudioBrand(), err
	}
	out.StockSearch, out.Ducking = stock == 1, duck == 1
	return out, nil
}

// SetStudioBrand validates and replaces the studio settings of an existing brand.
func (s *Store) SetStudioBrand(ctx context.Context, brandID string, v StudioBrand, now time.Time) error {
	if !models.IsValidSafeID(brandID) {
		return errors.New("некоректний ідентифікатор бренду")
	}
	if err := v.Validate(); err != nil {
		return err
	}
	return s.WithWriteTx(ctx, func(conn *sql.Conn) error {
		return writeStudio(ctx, conn, brandID, v, now)
	})
}

func writeStudio(ctx context.Context, conn *sql.Conn, brandID string, v StudioBrand, now time.Time) error {
	if err := mustExist(ctx, conn, "brands", brandID, "бренд не знайдено"); err != nil {
		return err
	}
	_, err := conn.ExecContext(ctx, `INSERT INTO studio_brand_settings(brand_id, shot_min_ms, shot_max_ms, hash_distance,
 stock_search, script_engine, tts_engine, voice_rate_pct, vad_pause_ms, music_volume_pct, ducking, preview_video, preview_voice, safe_zone, updated_at)
 VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT(brand_id) DO UPDATE SET shot_min_ms=excluded.shot_min_ms,
 shot_max_ms=excluded.shot_max_ms, hash_distance=excluded.hash_distance, stock_search=excluded.stock_search,
 script_engine=excluded.script_engine, tts_engine=excluded.tts_engine, voice_rate_pct=excluded.voice_rate_pct,
 vad_pause_ms=excluded.vad_pause_ms, music_volume_pct=excluded.music_volume_pct, ducking=excluded.ducking,
 preview_video=excluded.preview_video, preview_voice=excluded.preview_voice, safe_zone=excluded.safe_zone,
 updated_at=excluded.updated_at`,
		brandID, v.ShotMinMs, v.ShotMaxMs, v.HashDistance, boolInt(v.StockSearch), v.ScriptEngine, v.TTSEngine,
		v.VoiceRatePct, v.VADPauseMs, v.MusicVolumePct, boolInt(v.Ducking), v.PreviewVideo, v.PreviewVoice, v.SafeZone, FormatTime(now))
	return err
}

// SetBrandMediaSettings replaces the four per-brand media toggles of 0014.
func (s *Store) SetBrandMediaSettings(ctx context.Context, brandID string, m BrandMediaSettings, now time.Time) error {
	return s.WithWriteTx(ctx, func(conn *sql.Conn) error {
		res, err := conn.ExecContext(ctx, `UPDATE brands SET vad_trim_enabled=?, music_enabled=?, memes_enabled=?,
 overlays_enabled=?, updated_at=? WHERE id=?`, boolInt(m.VADTrim), boolInt(m.Music), boolInt(m.Memes), boolInt(m.Overlays), FormatTime(now), brandID)
		return affected(res, err, "бренд не знайдено")
	})
}

// ValidWeekMask reports whether mask is 168 hour flags with at least one open hour.
func ValidWeekMask(mask string) bool {
	return len(mask) == 168 && strings.Trim(mask, "01") == "" && strings.Contains(mask, "1")
}

// GetPostingHours returns the weekly hour grid of an account, or "" when the window applies.
func (s *Store) GetPostingHours(ctx context.Context, accountID string) (string, error) {
	var mask string
	err := s.reader.QueryRowContext(ctx, `SELECT week_mask FROM account_posting_hours WHERE account_id=?`, accountID).Scan(&mask)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return mask, err
}

// SetPostingHours stores the weekly grid of an account. An empty mask returns it to its window.
func (s *Store) SetPostingHours(ctx context.Context, accountID, mask string, now time.Time) error {
	if mask != "" && !ValidWeekMask(mask) {
		return errors.New("сітка годин має містити 168 позначок і хоча б одну відкриту годину")
	}
	return s.WithWriteTx(ctx, func(conn *sql.Conn) error {
		return writeHours(ctx, conn, accountID, mask, now)
	})
}

func writeHours(ctx context.Context, conn *sql.Conn, accountID, mask string, now time.Time) error {
	if err := mustExist(ctx, conn, "platform_accounts", accountID, "канал не знайдено"); err != nil {
		return err
	}
	if mask == "" {
		_, err := conn.ExecContext(ctx, `DELETE FROM account_posting_hours WHERE account_id=?`, accountID)
		return err
	}
	_, err := conn.ExecContext(ctx, `INSERT INTO account_posting_hours(account_id, week_mask, updated_at) VALUES(?,?,?)
 ON CONFLICT(account_id) DO UPDATE SET week_mask=excluded.week_mask, updated_at=excluded.updated_at`, accountID, mask, FormatTime(now))
	return err
}

// SetWarmupDays changes the Ramp-Up length of an account. It applies from the next schedule.
func (s *Store) SetWarmupDays(ctx context.Context, accountID string, days int, now time.Time) error {
	if days < 0 || days > 30 {
		return errors.New("прогрів має тривати від 0 до 30 днів")
	}
	return s.WithWriteTx(ctx, func(conn *sql.Conn) error {
		res, err := conn.ExecContext(ctx, `UPDATE platform_accounts SET warmup_days=?, updated_at=? WHERE id=?`, days, FormatTime(now), accountID)
		return affected(res, err, "канал не знайдено")
	})
}

func mustExist(ctx context.Context, conn *sql.Conn, table, id, missing string) error {
	var one int
	err := conn.QueryRowContext(ctx, `SELECT 1 FROM `+table+` WHERE id=?`, id).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return errors.New(missing)
	}
	return err
}

func affected(res sql.Result, err error, missing string) error {
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return errors.New(missing)
	}
	return nil
}

func boolInt(v bool) int {
	if v {
		return 1
	}
	return 0
}
