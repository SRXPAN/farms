// Package validator runs pre-flight ffprobe and audio loudness checks on rendered 9:16 videos before publication.
package validator

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"regexp"
	"strconv"
	"strings"

	"farms/internal/models"
)

// ErrInvalidMedia indicates a rendered video failed pre-flight technical checks.
var ErrInvalidMedia = errors.New(string(models.CoreErrInvalidMedia))

// RunFunc abstracts subprocess execution for ffprobe and ffmpeg volumedetect probes.
type RunFunc func(ctx context.Context, name string, args ...string) (string, error)

// Options configures thresholds for pre-flight video validation.
type Options struct {
	MinSizeBytes   int64
	MinDurationSec float64
	MaxDurationSec float64
	SilenceFloorDB float64
}

// Report holds measured technical properties of a validated 9:16 output video.
type Report struct {
	SizeBytes   int64   `json:"size_bytes"`
	Width       int     `json:"width"`
	Height      int     `json:"height"`
	DurationSec float64 `json:"duration_sec"`
	MaxVolumeDB float64 `json:"max_volume_db"`
}

var maxVolumeRe = regexp.MustCompile(`max_volume:\s*(-?\d+(?:\.\d+)?|-inf)\s*dB`)

// ValidateVideo verifies file integrity, size > 500 KB, video+audio streams, 9:16 ratio, duration, and non-zero loudness.
func ValidateVideo(ctx context.Context, run RunFunc, videoPath string, opts Options) (Report, error) {
	opts = withDefaults(opts)
	var rep Report

	p := strings.TrimSpace(videoPath)
	if p == "" || strings.HasSuffix(p, ".part") {
		return rep, fmt.Errorf("%w: некоректний шлях відео %q", ErrInvalidMedia, videoPath)
	}
	info, err := os.Stat(p)
	if err != nil || info.IsDir() {
		return rep, fmt.Errorf("%w: відеофайл не знайдено (%s)", ErrInvalidMedia, p)
	}
	rep.SizeBytes = info.Size()
	if rep.SizeBytes <= opts.MinSizeBytes {
		return rep, fmt.Errorf("%w: розмір %d байт <= порогу %d байт", ErrInvalidMedia, rep.SizeBytes, opts.MinSizeBytes)
	}

	probeOut, err := run(ctx, "ffprobe",
		"-v", "quiet",
		"-print_format", "json",
		"-show_format",
		"-show_streams",
		p,
	)
	if err != nil {
		return rep, fmt.Errorf("%w: помилка ffprobe: %v (%s)", ErrInvalidMedia, err, strings.TrimSpace(probeOut))
	}

	w, h, dur, hasAudio, pErr := parseProbeJSON(probeOut)
	if pErr != nil {
		return rep, fmt.Errorf("%w: %v", ErrInvalidMedia, pErr)
	}
	rep.Width, rep.Height, rep.DurationSec = w, h, dur

	if w <= 0 || h <= 0 {
		return rep, fmt.Errorf("%w: відсутній відеопотік", ErrInvalidMedia)
	}
	if !hasAudio {
		return rep, fmt.Errorf("%w: відсутній аудіопотік", ErrInvalidMedia)
	}

	aspect := float64(w) / float64(h)
	if math.Abs(aspect-9.0/16.0) > 0.03 {
		return rep, fmt.Errorf("%w: некоректний аспект %dx%d (очікується 9:16)", ErrInvalidMedia, w, h)
	}
	if dur < opts.MinDurationSec || dur > opts.MaxDurationSec+0.5 {
		return rep, fmt.Errorf("%w: тривалість %.2fs поза межами [%.0f..%.0fs]", ErrInvalidMedia, dur, opts.MinDurationSec, opts.MaxDurationSec)
	}

	volOut, vErr := run(ctx, "ffmpeg",
		"-hide_banner",
		"-i", p,
		"-af", "volumedetect",
		"-vn",
		"-f", "null",
		"-",
	)
	if vErr != nil {
		return rep, fmt.Errorf("%w: помилка volumedetect: %v", ErrInvalidMedia, vErr)
	}
	maxDB, mErr := parseMaxVolumeDB(volOut)
	if mErr != nil {
		return rep, fmt.Errorf("%w: %v", ErrInvalidMedia, mErr)
	}
	rep.MaxVolumeDB = maxDB
	if maxDB <= opts.SilenceFloorDB {
		return rep, fmt.Errorf("%w: занадто тихе аудіо (max_volume=%.1f dB <= %.1f dB)", ErrInvalidMedia, maxDB, opts.SilenceFloorDB)
	}

	return rep, nil
}

func withDefaults(o Options) Options {
	if o.MinSizeBytes <= 0 {
		o.MinSizeBytes = 500 * 1024
	}
	if o.MinDurationSec <= 0 {
		o.MinDurationSec = 15
	}
	if o.MaxDurationSec <= 0 {
		o.MaxDurationSec = 60
	}
	if o.SilenceFloorDB == 0 {
		o.SilenceFloorDB = -65.0
	}
	return o
}

func parseProbeJSON(raw string) (width, height int, duration float64, hasAudio bool, err error) {
	var parsed struct {
		Streams []struct {
			CodecType string `json:"codec_type"`
			Width     int    `json:"width"`
			Height    int    `json:"height"`
			Duration  string `json:"duration"`
		} `json:"streams"`
		Format struct {
			Duration string `json:"duration"`
		} `json:"format"`
	}
	if uErr := json.Unmarshal([]byte(raw), &parsed); uErr != nil {
		return 0, 0, 0, false, fmt.Errorf("некоректний JSON ffprobe: %w", uErr)
	}
	var streamDur string
	for _, st := range parsed.Streams {
		switch st.CodecType {
		case "video":
			if width == 0 && st.Width > 0 && st.Height > 0 {
				width, height = st.Width, st.Height
			}
			if streamDur == "" && st.Duration != "" {
				streamDur = st.Duration
			}
		case "audio":
			hasAudio = true
		}
	}
	rawDur := strings.TrimSpace(parsed.Format.Duration)
	if rawDur == "" {
		rawDur = strings.TrimSpace(streamDur)
	}
	if rawDur != "" {
		duration, _ = strconv.ParseFloat(rawDur, 64)
	}
	return width, height, duration, hasAudio, nil
}

func parseMaxVolumeDB(ffmpegOutput string) (float64, error) {
	m := maxVolumeRe.FindStringSubmatch(ffmpegOutput)
	if len(m) < 2 {
		return 0, errors.New("не знайдено max_volume у виводі volumedetect")
	}
	if m[1] == "-inf" {
		return math.Inf(-1), errors.New("аудіопотік повністю німий (-inf dB)")
	}
	dbVal, err := strconv.ParseFloat(m[1], 64)
	if err != nil {
		return 0, fmt.Errorf("некоректне значення max_volume %q: %w", m[1], err)
	}
	return dbVal, nil
}
