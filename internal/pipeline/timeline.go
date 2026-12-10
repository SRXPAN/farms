package pipeline

import (
	"errors"
	"fmt"
	"math"
	"path/filepath"

	"farms/internal/db"
	"farms/internal/models"
	"farms/internal/recipes"
)

// cutPadMs is the keyframe safety margin yt-dlp cut_section downloads around each clip. It is
// sent to the adapter explicitly (payload.pad_ms) so the core and the adapter agree on where a
// cut file starts on the source timeline.
const cutPadMs int64 = 1000

// renderWindow maps a clip onto the renderer's input file. All values are source-timeline ms.
type renderWindow struct {
	InputOffsetMs int64 // where the input file starts: 0 for the full donor, start-pad for a cut section
	StartMs       int64
	EndMs         int64
}

// DurationSec is the exact output duration the renderer must produce.
func (w renderWindow) DurationSec() float64 {
	return float64(w.EndMs-w.StartMs) / 1000.0
}

// clipRenderWindow returns the render window for clip. A clip that reuses the full donor media
// starts at 0; a yt-dlp cut section starts at max(0, start-cutPadMs). The renderer seeks to
// StartMs-InputOffsetMs and shifts subtitles by StartMs, so output t=0 is exactly StartMs.
func clipRenderWindow(clip db.SourceClip, src db.Source) renderWindow {
	w := renderWindow{StartMs: clip.StartMs, EndMs: clip.EndMs}
	if clip.ClipPath == nil || isFullSourceMedia(*clip.ClipPath, src) {
		return w
	}
	w.InputOffsetMs = max(0, clip.StartMs-cutPadMs)
	return w
}

func isFullSourceMedia(clipPath string, src db.Source) bool {
	return src.MediaPath != nil && *src.MediaPath != "" &&
		filepath.Clean(*src.MediaPath) == filepath.Clean(clipPath)
}

// clipBounds are the clip durations (seconds) the LLM may propose, clamped to the validator window
// so no rendered clip can exceed validator.Options.MaxDurationSec (default 60s).
type clipBounds struct {
	PromptMinSec int // what the prompt asks for (recipe minimum)
	AcceptMinSec int // what is still accepted without a correction round (validator minimum)
	MaxSec       int
}

func (e *Engine) clipBoundsFor(r recipes.Recipe) clipBounds {
	valMin, valMax := 15, 60
	if e.ValidatorOpts.MinDurationSec > 0 {
		valMin = int(math.Ceil(e.ValidatorOpts.MinDurationSec))
	}
	if e.ValidatorOpts.MaxDurationSec > 0 {
		valMax = int(math.Floor(e.ValidatorOpts.MaxDurationSec))
	}
	b := clipBounds{PromptMinSec: max(valMin, r.ClipMinDurationSec), AcceptMinSec: valMin, MaxSec: valMax}
	if r.ClipMaxDurationSec > 0 {
		b.MaxSec = min(valMax, r.ClipMaxDurationSec)
	}
	if b.PromptMinSec > b.MaxSec {
		b.PromptMinSec = b.AcceptMinSec
	}
	return b
}

// validateExtractedClips rejects empty answers and clips outside [AcceptMinSec, MaxSec].
func validateExtractedClips(res extractClipsResult, b clipBounds) error {
	if len(res.Clips) == 0 {
		return errors.New("LLM не повернув жодного кліпу")
	}
	for _, c := range res.Clips {
		d := c.EndMs - c.StartMs
		if c.StartMs < 0 || d < int64(b.AcceptMinSec)*1000 || d > int64(b.MaxSec)*1000 {
			return fmt.Errorf("некоректна тривалість кліпу [%d..%d] ms: дозволено %d..%d с",
				c.StartMs, c.EndMs, b.AcceptMinSec, b.MaxSec)
		}
	}
	return nil
}

// variantRankInSource returns the Drip-Feed order of variantID among the live (non FAILED /
// QUARANTINE) variants of one source_id, ordered by created_at. -1 means not found.
func variantRankInSource(sourceVariants []db.Variant, variantID string) int {
	rank := 0
	for _, v := range sourceVariants {
		if v.ID == variantID {
			return rank
		}
		if v.Status == string(models.VariantFailed) || v.Status == string(models.VariantQuarantine) {
			continue
		}
		rank++
	}
	return -1
}
