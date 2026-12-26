// Package validator measures rendered videos with ffprobe and one full FFmpeg decoding pass.
// It reports facts only. The verdict belongs to internal/qc.
package validator

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
)

// RunFunc abstracts subprocess execution for ffprobe and ffmpeg.
type RunFunc func(ctx context.Context, name string, args ...string) (string, error)

// Options bounds clips cut from donors (zero values = defaults).
type Options struct {
	MinDurationSec float64
	MaxDurationSec float64
}

// WithDefaults fills the donor clip range of 15..60 s.
func (o Options) WithDefaults() Options {
	if o.MinDurationSec <= 0 {
		o.MinDurationSec = 15
	}
	if o.MaxDurationSec <= 0 {
		o.MaxDurationSec = 60
	}
	return o
}

// Media holds the measured properties of one file. Problem is set when the file is missing or
// cannot be decoded, the remaining fields are then incomplete.
type Media struct {
	SizeBytes                        int64
	Width                            int
	Height                           int
	DurationSec                      float64
	VideoSec                         float64 // video stream length, 0 when the container does not report it
	AudioSec, VideoStart, AudioStart float64
	OpeningBlackSec                  float64
	Frozen                           bool
	FreezeAt, OpeningAt, BlackAt     float64 // seconds, relative to the rendered timeline
	HasAudio                         bool
	// Loudness is nil when no samples were measured, for example in a digitally silent track.
	PeakDB, MeanDB *float64
	// LUFS is the integrated loudness (EBU R128) of the whole audio track, nil when unmeasured.
	LUFS     *float64
	BlackSec float64
	Problem  string
}

var (
	peakRe    = regexp.MustCompile(`max_volume:\s*(-?\d+(?:\.\d+)?) dB`)
	meanRe    = regexp.MustCompile(`mean_volume:\s*(-?\d+(?:\.\d+)?) dB`)
	lufsRe    = regexp.MustCompile(`\bI:\s*(-?\d+(?:\.\d+)?) LUFS`)
	openingRe = regexp.MustCompile(`black_start:\s*(-?[\d.]+)\s+black_end:\s*([\d.]+)\s+black_duration:\s*([\d.]+)`)
	blackRe   = regexp.MustCompile(`black_duration:\s*(\d+(?:\.\d+)?)`)
	freezeRe  = regexp.MustCompile(`freeze_start:\s*(-?\d+(?:\.\d+)?(?:[eE][+-]?\d+)?)`)
)

// Probe measures a finished video. An error means the tools could not run at all (missing binary,
// cancelled context), so nothing is known about the file and the check may be repeated.
func Probe(ctx context.Context, run RunFunc, path string) (Media, error) {
	return ProbeWithFreeze(ctx, run, path, 1, "")
}

// ProbeWithFreeze measures black intervals down to one frame and lets FFmpeg
// handle even a freeze that continues through the last frame. A mascot moves over frozen footage and
// would hide it, so with hostSide the freeze is looked for on the opposite side, above the captions.
func ProbeWithFreeze(ctx context.Context, run RunFunc, path string, freezeSec float64, hostSide string) (Media, error) {
	var m Media
	info, err := os.Stat(strings.TrimSpace(path))
	if err != nil || !info.Mode().IsRegular() {
		m.Problem = "відеофайл не знайдено"
		return m, nil
	}
	if m.SizeBytes = info.Size(); m.SizeBytes == 0 {
		m.Problem = "відеофайл порожній"
		return m, nil
	}
	out, err := run(ctx, "ffprobe", "-v", "quiet", "-print_format", "json", "-show_format", "-show_streams", path)
	if broken, err := rejected(ctx, err); err != nil {
		return m, fmt.Errorf("ffprobe: %w", err)
	} else if broken || m.parse(out) != nil {
		m.Problem = "файл пошкоджений, ffprobe не читає його"
		return m, nil
	}
	if m.Width == 0 {
		return m, nil
	}
	// Decode both streams completely: a truncated or corrupt file fails here, not in the app.
	area := map[string]string{"left": "crop=iw*0.45:ih*0.7:iw*0.55:0,", "right": "crop=iw*0.33:ih*0.7:0:0,"}[hostSide]
	args := []string{"-hide_banner", "-nostats", "-xerror", "-i", path, "-map", "0:v:0", "-vf", "blackdetect=d=0.01," + area + "freezedetect=n=-50dB:d=" + strconv.FormatFloat(freezeSec, 'f', -1, 64)}
	if m.HasAudio {
		args = append(args, "-map", "0:a:0", "-af", "volumedetect,ebur128=framelog=verbose")
	}
	out, err = run(ctx, "ffmpeg", append(args, "-f", "null", "-")...)
	if broken, err := rejected(ctx, err); err != nil {
		return m, fmt.Errorf("ffmpeg: %w", err)
	} else if broken {
		m.Problem = "відео не декодується повністю"
		return m, nil
	}
	m.Frozen = strings.Contains(out, "freeze_start:")
	if hit := freezeRe.FindStringSubmatch(out); len(hit) == 2 {
		m.FreezeAt, _ = strconv.ParseFloat(hit[1], 64)
	}
	var longest, longestOpening float64
	for _, hit := range openingRe.FindAllStringSubmatch(out, -1) {
		start, _ := strconv.ParseFloat(hit[1], 64)
		length, _ := strconv.ParseFloat(hit[3], 64)
		if length > longest {
			longest, m.BlackAt = length, max(start, 0)
		}
		if start < 2 {
			visible := min(length, 2-max(0, start))
			m.OpeningBlackSec += visible
			if visible > longestOpening {
				longestOpening, m.OpeningAt = visible, max(start, 0)
			}
		}
	}
	m.PeakDB, m.MeanDB, m.LUFS = level(peakRe, out), level(meanRe, out), level(lufsRe, out)
	for _, hit := range blackRe.FindAllStringSubmatch(out, -1) {
		sec, _ := strconv.ParseFloat(hit[1], 64)
		m.BlackSec += sec
	}
	return m, nil
}

// rejected separates a tool that refused the file (exit code) from a tool that never ran.
func rejected(ctx context.Context, err error) (bool, error) {
	if err == nil {
		return false, nil
	}
	if ctx.Err() != nil {
		return false, ctx.Err()
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return true, nil
	}
	return false, err
}

func level(re *regexp.Regexp, out string) *float64 {
	hits := re.FindAllStringSubmatch(out, -1)
	if len(hits) == 0 {
		return nil
	}
	// The integrated EBU R128 summary follows any running frame readings.
	db, err := strconv.ParseFloat(hits[len(hits)-1][1], 64)
	if err != nil {
		return nil
	}
	return &db
}

func (m *Media) parse(raw string) error {
	var doc struct {
		Streams []struct {
			Start    string `json:"start_time"`
			Type     string `json:"codec_type"`
			Width    int    `json:"width"`
			Height   int    `json:"height"`
			Duration string `json:"duration"`
		} `json:"streams"`
		Format struct {
			Duration string `json:"duration"`
		} `json:"format"`
	}
	if err := json.Unmarshal([]byte(raw), &doc); err != nil {
		return err
	}
	for _, st := range doc.Streams {
		switch {
		case st.Type == "audio" && !m.HasAudio:
			m.AudioStart, _ = strconv.ParseFloat(st.Start, 64)
			m.AudioSec, _ = strconv.ParseFloat(st.Duration, 64)
			m.HasAudio = true
		case st.Type == "video" && m.Width == 0 && st.Width > 0 && st.Height > 0:
			m.VideoStart, _ = strconv.ParseFloat(st.Start, 64)
			m.Width, m.Height = st.Width, st.Height
			m.VideoSec, _ = strconv.ParseFloat(strings.TrimSpace(st.Duration), 64)
		}
	}
	m.DurationSec, _ = strconv.ParseFloat(strings.TrimSpace(doc.Format.Duration), 64)
	if m.DurationSec <= 0 {
		m.DurationSec = m.VideoSec
	}
	return nil
}
