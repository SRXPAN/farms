package pipeline

import (
	"context"

	"farms/internal/db"
)

// montageOf returns the brand's montage studio settings (0019). A read error keeps the long-standing
// look and is logged, so a broken row is visible in factory.log instead of silently ignored.
func (e *Engine) montageOf(ctx context.Context, brandID string) db.StudioU3 {
	if e.Store == nil {
		return db.DefaultStudioU3()
	}
	u, err := e.Store.GetStudioU3(ctx, brandID)
	if err != nil {
		e.warn(nil, "налаштування монтажу не прочитано, рендер з типовими", "brand_id", brandID, "err", err)
		return db.DefaultStudioU3()
	}
	return u
}

// montageExtras is what the montage studio adds to a render request: subtitle style, camera motion,
// smart crop, ducking depth and transition frequency. The renderer bounds every value again.
func montageExtras(u db.StudioU3) map[string]any {
	return map[string]any{
		"sub_style": map[string]any{"font": u.SubFont, "size": u.SubSize, "color": u.SubColor,
			"outline": u.SubOutline, "pos_pct": u.SubPosPct},
		"camera_motion": u.CameraMotion,
		"smart_crop":    u.YuNetCrop,
		"duck_db":       u.DuckDB,
		"sfx_freq_pct":  u.SFXFreqPct,
	}
}

// studioEncoder lets the brand pin a video encoder. A QC rebuild keeps its software encoder.
func studioEncoder(base string, u db.StudioU3) string {
	if base == "libx264" || u.RenderEncoder == "" || u.RenderEncoder == "auto" {
		return base
	}
	return u.RenderEncoder
}
