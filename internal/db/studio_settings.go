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
	ShotMinMs         int     `json:"shot_min_ms"`
	ShotMaxMs         int     `json:"shot_max_ms"`
	HashDistance      int     `json:"hash_distance"`
	StockSearch       bool    `json:"stock_search"`
	MinSceneSec       float64 `json:"min_scene_sec"`
	FilterBlack       bool    `json:"filter_black"`
	VisionFrames      int     `json:"vision_frames"`
	ScriptEngine      string  `json:"script_engine"`
	TonePreset        string  `json:"tone_preset"`
	CustomInstruction string  `json:"custom_instruction"`
	AngleStrictness   string  `json:"angle_strictness"`
	TTSEngine         string  `json:"tts_engine"`
	VoiceID           string  `json:"voice_id"`
	VoiceRatePct      int     `json:"voice_rate_pct"`
	VADPauseMs        int     `json:"vad_pause_ms"`
	VADKeepPauseMs    int     `json:"vad_keep_pause_ms"`
	VoiceLUFS         float64 `json:"voice_lufs"`
	MusicVolumePct    int     `json:"music_volume_pct"`
	Ducking           bool    `json:"ducking"`
	PreviewVideo      bool    `json:"preview_video"`
	PreviewVoice      bool    `json:"preview_voice"`
	SafeZone          string  `json:"safe_zone"`
	UpdatedAt         string  `json:"updated_at,omitempty"`
}

// Script and voice engines a brand may pin. Empty TTS engine and "auto" script engine follow .env.
var (
	ScriptEngines    = []string{"auto", "local", "cloud"}
	TTSEngines       = []string{"", "edge", "kokoro", "piper"}
	TonePresets      = []string{"dynamic_facts", "aggressive_hook", "storytelling", "top_list"}
	AngleStrictModes = []string{"strict", "balanced", "free"}
)

// DefaultStudioBrand returns the settings of a brand that never saved the studio.
func DefaultStudioBrand() StudioBrand {
	return StudioBrand{
		ShotMinMs: 2000, ShotMaxMs: 5000, HashDistance: MaxShotHammingDistance, StockSearch: true,
		MinSceneSec: 1.5, FilterBlack: true, VisionFrames: 3,
		ScriptEngine: "auto", TonePreset: "dynamic_facts", AngleStrictness: "strict",
		VoiceRatePct: 0, VADPauseMs: 300, VADKeepPauseMs: 120, VoiceLUFS: -14.0,
		MusicVolumePct: 22, Ducking: true, PreviewVideo: true, PreviewVoice: true,
	}
}

// Validate mirrors the CHECK constraints of 0017_node_studio.sql and 0018_studio_u2.sql.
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
	case s.MinSceneSec < 0.5 || s.MinSceneSec > 5.0:
		return errors.New("мін. довжина сцени PySceneDetect має бути від 0.5 до 5 с")
	case s.VisionFrames < 1 || s.VisionFrames > 3:
		return errors.New("кількість кадрів Vision має бути 1, 2 або 3")
	case !slices.Contains(ScriptEngines, s.ScriptEngine):
		return fmt.Errorf("невідомий рушій сценарію %q", s.ScriptEngine)
	case !slices.Contains(TonePresets, s.TonePreset):
		return fmt.Errorf("невідомий стиль сценарію %q", s.TonePreset)
	case len([]rune(s.CustomInstruction)) > 400:
		return errors.New("інструкція бренду не може перевищувати 400 символів")
	case !slices.Contains(AngleStrictModes, s.AngleStrictness):
		return fmt.Errorf("невідома жорсткість сюжетів %q", s.AngleStrictness)
	case !slices.Contains(TTSEngines, s.TTSEngine):
		return fmt.Errorf("невідомий рушій озвучки %q", s.TTSEngine)
	case len(s.VoiceID) > 96:
		return errors.New("некоректний ідентифікатор голосу")
	case s.VoiceRatePct < -20 || s.VoiceRatePct > 20:
		return errors.New("темп мовлення має бути від -20 до +20 %")
	case s.VADPauseMs < 200 || s.VADPauseMs > 500:
		return errors.New("поріг паузи має бути від 200 до 500 мс")
	case s.VADKeepPauseMs < 80 || s.VADKeepPauseMs > 200:
		return errors.New("довжина мікропаузи має бути від 80 до 200 мс")
	case s.VoiceLUFS < -18.0 || s.VoiceLUFS > -10.0:
		return errors.New("цільова гучність має бути від -18 до -10 LUFS")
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
	var stock, duck, filterBlack int
	err := reader.QueryRowContext(ctx, `SELECT shot_min_ms, shot_max_ms, hash_distance, stock_search,
 min_scene_sec, filter_black, vision_frames, script_engine, tone_preset, custom_instruction, angle_strictness,
 tts_engine, voice_id, voice_rate_pct, vad_pause_ms, vad_keep_pause_ms, voice_lufs,
 music_volume_pct, ducking, preview_video, preview_voice, safe_zone, updated_at FROM studio_brand_settings WHERE brand_id=?`, brandID).
		Scan(&out.ShotMinMs, &out.ShotMaxMs, &out.HashDistance, &stock,
			&out.MinSceneSec, &filterBlack, &out.VisionFrames, &out.ScriptEngine, &out.TonePreset, &out.CustomInstruction, &out.AngleStrictness,
			&out.TTSEngine, &out.VoiceID, &out.VoiceRatePct, &out.VADPauseMs, &out.VADKeepPauseMs, &out.VoiceLUFS,
			&out.MusicVolumePct, &duck, &out.PreviewVideo, &out.PreviewVoice, &out.SafeZone, &out.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return DefaultStudioBrand(), nil
	}
	if err != nil {
		return DefaultStudioBrand(), err
	}
	out.StockSearch, out.Ducking, out.FilterBlack = stock == 1, duck == 1, filterBlack == 1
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
 stock_search, min_scene_sec, filter_black, vision_frames, script_engine, tone_preset, custom_instruction, angle_strictness,
 tts_engine, voice_id, voice_rate_pct, vad_pause_ms, vad_keep_pause_ms, voice_lufs,
 music_volume_pct, ducking, preview_video, preview_voice, safe_zone, updated_at)
 VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT(brand_id) DO UPDATE SET shot_min_ms=excluded.shot_min_ms,
 shot_max_ms=excluded.shot_max_ms, hash_distance=excluded.hash_distance, stock_search=excluded.stock_search,
 min_scene_sec=excluded.min_scene_sec, filter_black=excluded.filter_black, vision_frames=excluded.vision_frames,
 script_engine=excluded.script_engine, tone_preset=excluded.tone_preset, custom_instruction=excluded.custom_instruction,
 angle_strictness=excluded.angle_strictness, tts_engine=excluded.tts_engine, voice_id=excluded.voice_id,
 voice_rate_pct=excluded.voice_rate_pct, vad_pause_ms=excluded.vad_pause_ms, vad_keep_pause_ms=excluded.vad_keep_pause_ms,
 voice_lufs=excluded.voice_lufs, music_volume_pct=excluded.music_volume_pct, ducking=excluded.ducking,
 preview_video=excluded.preview_video, preview_voice=excluded.preview_voice, safe_zone=excluded.safe_zone,
 updated_at=excluded.updated_at`,
		brandID, v.ShotMinMs, v.ShotMaxMs, v.HashDistance, boolInt(v.StockSearch),
		v.MinSceneSec, boolInt(v.FilterBlack), v.VisionFrames, v.ScriptEngine, v.TonePreset, strings.TrimSpace(v.CustomInstruction), v.AngleStrictness,
		v.TTSEngine, strings.TrimSpace(v.VoiceID), v.VoiceRatePct, v.VADPauseMs, v.VADKeepPauseMs, v.VoiceLUFS,
		v.MusicVolumePct, boolInt(v.Ducking), v.PreviewVideo, v.PreviewVoice, v.SafeZone, FormatTime(now))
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
