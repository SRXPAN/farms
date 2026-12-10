package pipeline

import (
	"context"
	"fmt"

	"farms/internal/triage"
)

// inspectDownloadedMedia builds the triage input for a freshly ingested donor.
//
//   - Full download (media_path): ffprobe + cropdetect on the media file itself.
//   - Audio-first (audio_path, no media_path): yt-dlp downloads only the audio track plus a 3 s
//     video-only 360p probe used purely for cropdetect. Audio presence therefore comes from the
//     downloaded audio_path and width/height/duration from yt-dlp --dump-json. (Regression B6: the
//     probe used to be treated as the donor itself, so every audio-first donor failed with
//     "відсутня аудіодоріжка" and a 3 s duration.)
func (e *Engine) inspectDownloadedMedia(ctx context.Context, data map[string]any) triage.MediaInfo {
	mediaPath, audioPath, probePath := strVal(data, "media_path"), strVal(data, "audio_path"), strVal(data, "probe_path")
	meta := triage.MediaInfo{
		Width:       intVal(data, "width"),
		Height:      intVal(data, "height"),
		DurationSec: floatVal(data, "duration_sec"),
		HasAudio:    true, // the adapter rejects donors with acodec=none before downloading
	}

	if mediaPath != "" {
		info := meta
		if probed, err := triage.ProbeVideoFile(ctx, e.runCmd, mediaPath); err == nil {
			info = probed
		}
		if cw, ch, err := triage.DetectActiveCrop(ctx, e.runCmd, mediaPath, info.DurationSec); err == nil {
			info.CropWidth, info.CropHeight = cw, ch
		}
		return info
	}

	info := meta
	info.HasAudio = audioPath != ""
	if audioPath != "" {
		if a, err := triage.ProbeVideoFile(ctx, e.runCmd, audioPath); err == nil {
			info.HasAudio = a.HasAudio
		}
	}
	if probePath == "" {
		return info
	}
	probe, err := triage.ProbeVideoFile(ctx, e.runCmd, probePath)
	if err != nil {
		return info
	}
	if info.Width == 0 || info.Height == 0 {
		info.Width, info.Height = probe.Width, probe.Height
	}
	// cropdetect must sample the probe's own (≈3 s) timeline, then scale to the dump-json size.
	if cw, ch, cErr := triage.DetectActiveCrop(ctx, e.runCmd, probePath, probe.DurationSec); cErr == nil && probe.Width > 0 {
		scale := float64(info.Width) / float64(probe.Width)
		info.CropWidth, info.CropHeight = int(float64(cw)*scale), int(float64(ch)*scale)
	}
	return info
}

// unsupportedReason explains in plain words why a classified donor has no active recipe.
func unsupportedReason(p triage.Passport) string {
	switch {
	case p.Pillarboxed:
		return fmt.Sprintf("вертикальне відео в рамці 16:9 (pillarbox, активна зона %dx%d) — long_talking_basic приймає лише горизонтальних донорів",
			p.EffectiveWidth, p.EffectiveHeight)
	case p.Orientation == "9:16":
		return "вертикальне 9:16 — потрібен горизонтальний 16:9 донор (Shorts/TikTok-донори — рецепти Фази 4)"
	case p.Orientation == "1:1":
		return "квадратне 1:1 — потрібен горизонтальний 16:9 донор"
	case p.DurationSec < 120:
		return fmt.Sprintf("тривалість %.0fs < 120s — long_talking_basic потребує донора довше 2 хв", p.DurationSec)
	default:
		return fmt.Sprintf("тип донора %q не підтримується активними рецептами", p.SourceType)
	}
}
