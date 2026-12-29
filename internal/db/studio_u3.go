package db

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"
	"time"

	"farms/internal/models"
)

// StudioU3 holds extended Render, QC, and Analytics Shield controls added in Wave U3.
type StudioU3 struct {
	SubFont         string  `json:"sub_font"`
	SubSize         int     `json:"sub_size"`
	SubColor        string  `json:"sub_color"`
	SubOutline      int     `json:"sub_outline"`
	SubPosPct       int     `json:"sub_pos_pct"`
	CameraMotion    string  `json:"camera_motion"`
	YuNetCrop       bool    `json:"yunet_crop"`
	DuckDB          int     `json:"duck_db"`
	SFXFreqPct      int     `json:"sfx_freq_pct"`
	RenderEncoder   string  `json:"render_encoder"`
	QCBlackStartSec float64 `json:"qc_black_start_sec"`
	QCFreezeSec     float64 `json:"qc_freeze_sec"`
	QCLUFSMin       float64 `json:"qc_lufs_min"`
	QCLUFSMax       float64 `json:"qc_lufs_max"`
	QCAVSyncMs      int     `json:"qc_av_sync_ms"`
	QCDurMinSec     int     `json:"qc_dur_min_sec"`
	QCDurMaxSec     int     `json:"qc_dur_max_sec"`
	ShieldMinViews  int     `json:"shield_min_views"`
}

var (
	cameraMotions  = []string{"zoom_in", "zoom_out", "pan", "mix"}
	renderEncoders = []string{"auto", "h264_amf", "libx264"}
)

// DefaultStudioU3 returns safe defaults matching migration 0019_studio_u3.sql.
func DefaultStudioU3() StudioU3 {
	return StudioU3{
		SubFont: "Montserrat-Bold", SubSize: 64, SubColor: "#2EC4C4", SubOutline: 4, SubPosPct: 28,
		CameraMotion: "mix", YuNetCrop: true, DuckDB: -12, SFXFreqPct: 40, RenderEncoder: "auto",
		QCBlackStartSec: 0.45, QCFreezeSec: 1.0, QCLUFSMin: -24.0, QCLUFSMax: -9.0,
		QCAVSyncMs: 120, QCDurMinSec: 15, QCDurMaxSec: 90, ShieldMinViews: 50,
	}
}

// Validate checks bounds matching 0019_studio_u3.sql.
func (u StudioU3) Validate() error {
	switch {
	case strings.TrimSpace(u.SubFont) == "" || len(u.SubFont) > 64:
		return errors.New("некоректна назва шрифту")
	case u.SubSize < 36 || u.SubSize > 96:
		return errors.New("розмір субтитрів має бути 36–96")
	case len(u.SubColor) != 7 || u.SubColor[0] != '#':
		return errors.New("колір субтитрів має бути #RRGGBB")
	case u.SubOutline < 0 || u.SubOutline > 8:
		return errors.New("обводка має бути 0–8 px")
	case u.SubPosPct < 15 || u.SubPosPct > 50:
		return errors.New("висота субтитрів має бути 15–50%")
	case !slices.Contains(cameraMotions, u.CameraMotion):
		return errors.New("невідомий режим камери")
	case u.DuckDB < -24 || u.DuckDB > -4:
		return errors.New("глибина дакінгу має бути -24..-4 дБ")
	case u.SFXFreqPct < 0 || u.SFXFreqPct > 100:
		return errors.New("частота SFX має бути 0–100%")
	case !slices.Contains(renderEncoders, u.RenderEncoder):
		return errors.New("невідомий кодер відео")
	case u.QCBlackStartSec < 0.1 || u.QCBlackStartSec > 2.0:
		return errors.New("чорний старт має бути 0.1–2.0 с")
	case u.QCFreezeSec < 0.5 || u.QCFreezeSec > 3.0:
		return errors.New("поріг фризів має бути 0.5–3.0 с")
	case u.QCLUFSMin < -36 || u.QCLUFSMin > -12 || u.QCLUFSMax < -18 || u.QCLUFSMax > -3 || u.QCLUFSMax <= u.QCLUFSMin:
		return errors.New("перевірте діапазон LUFS")
	case u.QCAVSyncMs < 40 || u.QCAVSyncMs > 400:
		return errors.New("допуск A/V синхрону має бути 40–400 мс")
	case u.QCDurMinSec < 5 || u.QCDurMinSec > 60 || u.QCDurMaxSec < 20 || u.QCDurMaxSec > 180 || u.QCDurMaxSec <= u.QCDurMinSec:
		return errors.New("перевірте межі тривалості")
	case u.ShieldMinViews < 5 || u.ShieldMinViews > 500:
		return errors.New("поріг захисту має бути 5–500 переглядів")
	}
	return nil
}

// GetStudioU3 reads extended studio controls for a brand (defaults when row is absent).
func (s *Store) GetStudioU3(ctx context.Context, brandID string) (StudioU3, error) {
	out := DefaultStudioU3()
	if brandID == "" {
		return out, nil
	}
	var yunet int
	err := s.reader.QueryRowContext(ctx, `SELECT sub_font, sub_size, sub_color, sub_outline, sub_pos_pct,
 camera_motion, yunet_crop, duck_db, sfx_freq_pct, render_encoder,
 qc_black_start_sec, qc_freeze_sec, qc_lufs_min, qc_lufs_max, qc_av_sync_ms, qc_dur_min_sec, qc_dur_max_sec,
 shield_min_views FROM studio_brand_settings WHERE brand_id=?`, brandID).
		Scan(&out.SubFont, &out.SubSize, &out.SubColor, &out.SubOutline, &out.SubPosPct,
			&out.CameraMotion, &yunet, &out.DuckDB, &out.SFXFreqPct, &out.RenderEncoder,
			&out.QCBlackStartSec, &out.QCFreezeSec, &out.QCLUFSMin, &out.QCLUFSMax, &out.QCAVSyncMs, &out.QCDurMinSec, &out.QCDurMaxSec,
			&out.ShieldMinViews)
	if errors.Is(err, sql.ErrNoRows) {
		return DefaultStudioU3(), nil
	}
	if err != nil {
		return DefaultStudioU3(), err
	}
	out.YuNetCrop = yunet == 1
	return out, nil
}

// SetStudioU3 persists extended studio controls for an existing brand (ensuring the row exists).
func (s *Store) SetStudioU3(ctx context.Context, brandID string, u StudioU3, now time.Time) error {
	if !models.IsValidSafeID(brandID) {
		return errors.New("некоректний ідентифікатор бренду")
	}
	if err := u.Validate(); err != nil {
		return err
	}
	return s.WithWriteTx(ctx, func(conn *sql.Conn) error {
		if err := mustExist(ctx, conn, "brands", brandID, "бренд не знайдено"); err != nil {
			return err
		}
		var one int
		err := conn.QueryRowContext(ctx, `SELECT 1 FROM studio_brand_settings WHERE brand_id=?`, brandID).Scan(&one)
		if errors.Is(err, sql.ErrNoRows) {
			if err := writeStudio(ctx, conn, brandID, DefaultStudioBrand(), now); err != nil {
				return err
			}
		} else if err != nil {
			return err
		}
		_, err = conn.ExecContext(ctx, `UPDATE studio_brand_settings SET
 sub_font=?, sub_size=?, sub_color=?, sub_outline=?, sub_pos_pct=?,
 camera_motion=?, yunet_crop=?, duck_db=?, sfx_freq_pct=?, render_encoder=?,
 qc_black_start_sec=?, qc_freeze_sec=?, qc_lufs_min=?, qc_lufs_max=?, qc_av_sync_ms=?, qc_dur_min_sec=?, qc_dur_max_sec=?,
 shield_min_views=?, updated_at=? WHERE brand_id=?`,
			u.SubFont, u.SubSize, u.SubColor, u.SubOutline, u.SubPosPct,
			u.CameraMotion, boolInt(u.YuNetCrop), u.DuckDB, u.SFXFreqPct, u.RenderEncoder,
			u.QCBlackStartSec, u.QCFreezeSec, u.QCLUFSMin, u.QCLUFSMax, u.QCAVSyncMs, u.QCDurMinSec, u.QCDurMaxSec,
			u.ShieldMinViews, FormatTime(now), brandID)
		return err
	})
}

// RejectVariantToQuarantine moves REVIEW_BUFFER or unexported READY variant into QUARANTINE.
func (s *Store) RejectVariantToQuarantine(ctx context.Context, variantID string, now time.Time) error {
	if !models.IsValidSafeID(variantID) {
		return errors.New("некоректний ідентифікатор варіанта")
	}
	return s.WithWriteTx(ctx, func(conn *sql.Conn) error {
		var status string
		err := conn.QueryRowContext(ctx, `SELECT status FROM variants WHERE id=?`, variantID).Scan(&status)
		if errors.Is(err, sql.ErrNoRows) {
			return errors.New("варіант не знайдено")
		}
		if err != nil {
			return err
		}
		if status != "REVIEW_BUFFER" && status != "READY" {
			return errors.New("відхилити можна лише відео на перевірці або готове до планування")
		}
		var active int
		if err := conn.QueryRowContext(ctx, `SELECT COUNT(1) FROM publications WHERE variant_id=? AND `+takenPost, variantID).Scan(&active); err != nil {
			return err
		}
		if active > 0 {
			return errors.New("відео вже має активну публікацію або могло вже вийти")
		}
		if _, err = conn.ExecContext(ctx, `UPDATE variants SET status='QUARANTINE', updated_at=? WHERE id=?`, FormatTime(now), variantID); err != nil {
			return err
		}
		return dropFailed(ctx, conn, variantID, now)
	})
}
