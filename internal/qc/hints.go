package qc

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"farms/internal/validator"
)

// Hints are advisory signals from filters FFmpeg already has (OSS #8). They never fail QC: the
// operator reads them in the QC studio next to the checks.
var (
	blurMean  = regexp.MustCompile(`blur mean:\s*([0-9.]+)`)
	silenceAt = regexp.MustCompile(`silence_start:\s*([0-9.]+)`)
	silenceTo = regexp.MustCompile(`silence_end:\s*([0-9.]+)\s*\|\s*silence_duration:\s*([0-9.]+)`)
)

// blurOf measures the mean blur of a short window (higher is blurrier).
func blurOf(ctx context.Context, run validator.RunFunc, video string, start, length float64) (float64, bool) {
	out, _ := run(ctx, "ffmpeg", "-hide_banner", "-nostats", "-ss", fmt.Sprintf("%.2f", start), "-t", fmt.Sprintf("%.2f", length),
		"-i", video, "-an", "-vf", "blurdetect", "-f", "null", "-")
	m := blurMean.FindStringSubmatch(out)
	if m == nil {
		return 0, false
	}
	v, err := strconv.ParseFloat(m[1], 64)
	return v, err == nil
}

// AddHints adds a blurry-opening hint (the first 1.5 s against the middle of the same video) and a
// narration dropout hint (silence in the voice track, before music, longer than the planned pauses).
func AddHints(ctx context.Context, run validator.RunFunc, r *Report, video, voice string, maxPauseMs int) {
	if r == nil || r.DurationSec < 4 {
		return
	}
	opening, ok1 := blurOf(ctx, run, video, 0, 1.5)
	middle, ok2 := blurOf(ctx, run, video, r.DurationSec/2-0.75, 1.5)
	if ok1 && ok2 && middle > 0 {
		blurry := opening > middle*1.3 && opening-middle > 1.5
		r.hint("opening_blur", !blurry, fmt.Sprintf("різкість старту %.1f, середини %.1f (більше — розмитіше)", opening, middle))
	}
	if strings.TrimSpace(voice) == "" {
		return
	}
	minGap := max(0.8, float64(maxPauseMs)/1000+0.3)
	out, _ := run(ctx, "ffmpeg", "-hide_banner", "-nostats", "-i", voice, "-af",
		fmt.Sprintf("silencedetect=noise=-40dB:d=%.2f", minGap), "-f", "null", "-")
	var gaps []string
	starts := silenceAt.FindAllStringSubmatch(out, -1)
	for i, end := range silenceTo.FindAllStringSubmatch(out, -1) {
		if i >= len(starts) {
			break
		}
		at, _ := strconv.ParseFloat(starts[i][1], 64)
		stop, _ := strconv.ParseFloat(end[1], 64)
		dur, _ := strconv.ParseFloat(end[2], 64)
		if at < 0.3 || stop >= r.DurationSec-0.3 { // lead-in and tail are planned
			continue
		}
		gaps = append(gaps, fmt.Sprintf("%.1f с на %.1f с", dur, at))
	}
	detail := fmt.Sprintf("тиша в голосі довша за %.1f с: немає", minGap)
	if len(gaps) > 0 {
		detail = fmt.Sprintf("тиша в голосі довша за %.1f с: %s", minGap, strings.Join(gaps, ", "))
	}
	r.hint("voice_gap", len(gaps) == 0, detail)
}

func (r *Report) hint(name string, ok bool, detail string) {
	r.Hints = append(r.Hints, Check{Name: name, OK: ok, Detail: detail})
}
