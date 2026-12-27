package db

import (
	"context"
	"database/sql"
	"errors"
	"regexp"
	"slices"
	"strings"
	"time"

	"farms/internal/models"
)

// HostStyle is the on-screen host of a brand and the pace of its montage (0031).
type HostStyle struct {
	Mascot      string  `json:"mascot"` // "auto", "" (off), a built-in ID or "file:<name>"
	MascotHue   int     `json:"mascot_hue"`
	SizePct     int     `json:"mascot_size_pct"`
	Side        string  `json:"mascot_side"`
	PaceSec     float64 `json:"pace_sec"`
	SubKeyColor string  `json:"sub_key_color"`
	AutoSFX     bool    `json:"auto_sfx"`
	ShowStyle   string  `json:"show_style"` // auto, shots, host or mixed (0037)
}

// DefaultHostStyle matches the column defaults of migration 0031.
func DefaultHostStyle() HostStyle {
	return HostStyle{Mascot: "auto", SizePct: 38, Side: "left", PaceSec: 2.8, SubKeyColor: "#FFB020", AutoSFX: true, ShowStyle: "auto"}
}

var (
	hexColorRe = regexp.MustCompile(`^#[0-9A-Fa-f]{6}$`)
	mascotRe   = regexp.MustCompile(`^([a-z0-9_-]{0,32}|file:[a-zA-Z0-9._-]{1,100})$`)
)

func (h HostStyle) Validate() error {
	switch {
	case !mascotRe.MatchString(h.Mascot):
		return errors.New("невідомий маскот")
	case h.MascotHue < 0 || h.MascotHue > 359:
		return errors.New("відтінок маскота має бути 0–359")
	case h.SizePct < 20 || h.SizePct > 45:
		return errors.New("розмір маскота має бути 20–45%")
	case h.Side != "left" && h.Side != "right":
		return errors.New("маскот стоїть ліворуч або праворуч")
	case h.PaceSec != 0 && (h.PaceSec < 1.5 || h.PaceSec > 6):
		return errors.New("темп має бути 1,5–6 с або 0")
	case h.SubKeyColor != "" && !hexColorRe.MatchString(h.SubKeyColor):
		return errors.New("колір ключових слів має бути #RRGGBB")
	case !slices.Contains([]string{"auto", "shots", "host", "mixed"}, h.ShowStyle):
		return errors.New("невідомий стиль показу")
	}
	return nil
}

// GetHostStyle returns the settings of a brand and its place among all brands, which picks the
// automatic character. Brands are archived, never deleted, so the place does not change.
func (s *Store) GetHostStyle(ctx context.Context, brandID string) (h HostStyle, order int, err error) {
	h = DefaultHostStyle()
	err = s.reader.QueryRowContext(ctx, `SELECT mascot, mascot_hue, mascot_size_pct, mascot_side, pace_sec, sub_key_color, auto_sfx, show_style
 FROM studio_brand_settings WHERE brand_id=?`, brandID).
		Scan(&h.Mascot, &h.MascotHue, &h.SizePct, &h.Side, &h.PaceSec, &h.SubKeyColor, &h.AutoSFX, &h.ShowStyle)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return DefaultHostStyle(), 0, err
	}
	err = s.reader.QueryRowContext(ctx, `SELECT count(*) FROM brands b, brands me WHERE me.id=?
 AND (b.created_at<me.created_at OR b.created_at=me.created_at AND b.id<me.id)`, brandID).Scan(&order)
	return h, order, err
}

func (s *Store) SetHostStyle(ctx context.Context, brandID string, h HostStyle, now time.Time) error {
	if !models.IsValidSafeID(brandID) {
		return errors.New("некоректний ідентифікатор бренду")
	}
	style := h.ShowStyle
	if style == "" { // a request of an older page keeps what is stored
		h.ShowStyle = "auto"
	}
	if err := h.Validate(); err != nil {
		return err
	}
	return s.WithWriteTx(ctx, func(c *sql.Conn) error {
		if err := mustExist(ctx, c, "brands", brandID, "бренд не знайдено"); err != nil {
			return err
		}
		if strings.HasPrefix(h.Mascot, "art_") && len(h.Mascot) == 28 {
			a, err := scanEdition(c.QueryRowContext(ctx, artSelect+" AND substr(digest,1,24)=?", brandID, h.Mascot[4:]))
			if err != nil || a.Allowed() != nil {
				return ErrArtChanged
			}
		}
		var one int
		err := c.QueryRowContext(ctx, `SELECT 1 FROM studio_brand_settings WHERE brand_id=?`, brandID).Scan(&one)
		if errors.Is(err, sql.ErrNoRows) {
			err = writeStudio(ctx, c, brandID, DefaultStudioBrand(), now)
		}
		if err != nil {
			return err
		}
		_, err = c.ExecContext(ctx, `UPDATE studio_brand_settings SET mascot=?, mascot_hue=?, mascot_size_pct=?, mascot_side=?,
 pace_sec=?, sub_key_color=?, auto_sfx=?, show_style=CASE WHEN ?='' THEN show_style ELSE ? END, updated_at=? WHERE brand_id=?`,
			h.Mascot, h.MascotHue, h.SizePct, h.Side, h.PaceSec, h.SubKeyColor, h.AutoSFX, style, style, FormatTime(now), brandID)
		return err
	})
}
