package pipeline

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"

	"farms/internal/models"
	"farms/internal/qc"
	"farms/internal/runner"
)

// composition tells what foreign text a donor clip still shows after the vertical render. The clip itself
// is never changed or deleted because of it.
type composition struct {
	Frames int    `json:"frames"`
	Text   int    `json:"text"`  // frames with any foreign text
	Label  string `json:"label"` // clear | text | captions | hud
	Clash  bool   `json:"clash"` // it lies under our own captions
}

func (c *composition) hint() (qc.Check, bool) {
	if c == nil {
		return qc.Check{}, false
	}
	detail := "сторонніх написів не видно"
	switch {
	case c.Clash:
		detail = "чужий текст лежить під нашими субтитрами, перегляньте ролик"
	case c.Label == "captions":
		detail = "на відео донора є власні субтитри"
	case c.Label == "hud":
		detail = "по кутах відео донора є написи"
	}
	return qc.Check{Name: "composition", OK: !c.Clash && c.Label != "captions" && c.Label != "hud", Detail: detail}, true
}

// captionBand is where our captions stand in thousandths of the height: the bottom margin of the style and
// up to two lines above it.
func captionBand(style any) [2]int {
	margin, size := 26, 68
	if s, ok := style.(map[string]any); ok {
		if v := int(floatOf(s["pos_pct"])); v > 0 {
			margin = max(25, min(50, v))
		}
		if v := int(floatOf(s["size"])); v > 0 {
			size = max(36, min(96, v))
		}
	}
	bottom := 1000 - margin*10
	return [2]int{bottom - size*2500/1920, bottom}
}

func floatOf(v any) float64 {
	raw, _ := json.Marshal(v)
	var f float64
	_ = json.Unmarshal(raw, &f)
	return f
}

// checkComposition looks at the frames of the donor inside the finished frame. Without the local detector
// the answer is unknown, never «clear».
func (e *Engine) checkComposition(ctx context.Context, clip, brand, workdir string, w renderWindow, style any, frame *donorFrame) (*composition, error) {
	dir := filepath.Join(e.Root, "adapters", "ingestion", "footage_scout")
	manifest, err := runner.LoadManifest(filepath.Join(dir, "adapter.json"))
	if err != nil {
		return nil, err
	}
	if !filepath.IsAbs(clip) {
		clip = filepath.Join(e.Root, clip)
	}
	var placed []int
	if frame != nil {
		placed = frame.Placed
	}
	from := float64(w.StartMs-w.InputOffsetMs) / 1000
	out, err := e.Runner.Execute(ctx, runner.Call{Manifest: manifest, AdapterDir: dir, Request: models.AdapterRequest{
		JobID: filepath.Base(workdir), Stage: models.StageIngestion, SchemaVersion: "1.1", BrandID: &brand, Workdir: filepath.Join(workdir, "composition"),
		Payload: map[string]any{"action": "inspect_composition", "project_root": e.Root, "clip": clip, "start_sec": from, "end_sec": from + w.DurationSec(),
			"captions_band": captionBand(style), "placed": placed}}})
	if err != nil {
		return nil, err
	}
	if out.Result == nil {
		return nil, errors.New("порожня відповідь перевірки композиції")
	}
	raw, err := json.Marshal(out.Result.Data["composition"])
	if err != nil {
		return nil, err
	}
	var c *composition
	if err := json.Unmarshal(raw, &c); err != nil || c == nil || c.Frames == 0 {
		return nil, err
	}
	return c, nil
}
