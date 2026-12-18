// Package qc decides whether a rendered video may be published without a human looking at it.
package qc

import (
	"context"
	"fmt"
	"math"
	"os"
	"strings"
	"time"

	"farms/internal/db"
	"farms/internal/validator"
)

// The renderer normalizes speech to -14 LUFS with a -1 dB peak, so these levels are only reached
// when the voice is missing or damaged.
const (
	minSizeBytes = 500 * 1024
	minPeakDB    = -20
	minMeanDB    = -40
	maxBlackPart = 0.25
	streamGapSec = 0.25
	frameWidth   = 1080
	frameHeight  = 1920
)

// Limits is the length expected from a video.
type Limits struct {
	Name           string
	MinSec, MaxSec float64
	ExpectedSec    float64
}

// Check is one verified property. Detail is ready to be shown to the operator.
type Check struct {
	Name   string `json:"name"`
	OK     bool   `json:"ok"`
	Detail string `json:"detail"`
}

// Report is stored with the variant.
type Report struct {
	CheckedAt string   `json:"checked_at"`
	Limits    string   `json:"limits"`
	Checks    []Check  `json:"checks"`
	Reasons   []string `json:"reasons"`
	// DurationSec is the measured file length.
	DurationSec float64 `json:"duration_sec"`
	// Measure keeps the raw numbers behind the checks for the QC dashboard.
	Measure *Measure `json:"measure,omitempty"`
}

// Measure is what the validator measured, in units the operator reads directly.
type Measure struct {
	PeakDB       *float64 `json:"peak_db,omitempty"`
	MeanDB       *float64 `json:"mean_db,omitempty"`
	LUFS         *float64 `json:"lufs,omitempty"`
	OpeningBlack float64  `json:"opening_black_sec"`
	BlackSec     float64  `json:"black_sec"`
	Frozen       bool     `json:"frozen"`
	AudioSec     float64  `json:"audio_sec"`
	VideoSec     float64  `json:"video_sec"`
	StartGapMs   int64    `json:"start_gap_ms"`
	EndGapMs     int64    `json:"end_gap_ms"`
	HasAudio     bool     `json:"has_audio"`
	Width        int      `json:"width"`
	Height       int      `json:"height"`
}

// Status is the verdict stored in qc_status.
func (r Report) Status() string {
	if len(r.Reasons) == 0 {
		return db.QCPassed
	}
	return db.QCFailed
}

// Inspect runs every check, so one report names all problems. An error means the tools could not
// run, not that the video is bad.
func Inspect(ctx context.Context, run validator.RunFunc, video, subs string, l Limits, now time.Time) (Report, error) {
	r := Report{CheckedAt: db.FormatTime(now), Reasons: []string{}, Limits: fmt.Sprintf("%s · %.0f–%.0f с", l.Name, l.MinSec, l.MaxSec)}
	m, err := validator.Probe(ctx, run, video)
	if err != nil {
		return r, err
	}
	r.DurationSec = m.DurationSec
	r.Measure = &Measure{PeakDB: m.PeakDB, MeanDB: m.MeanDB, LUFS: m.LUFS, OpeningBlack: m.OpeningBlackSec, BlackSec: m.BlackSec, Frozen: m.Frozen,
		AudioSec: m.AudioSec, VideoSec: m.VideoSec, HasAudio: m.HasAudio, Width: m.Width, Height: m.Height,
		StartGapMs: int64(math.Round(math.Abs(m.AudioStart-m.VideoStart) * 1000)),
		EndGapMs:   int64(math.Round(math.Abs(m.VideoStart+m.VideoSec-m.AudioStart-m.AudioSec) * 1000))}
	r.add("file", m.Problem == "" && m.SizeBytes > minSizeBytes, either(m.Problem, fmt.Sprintf("файл %d КБ", m.SizeBytes/1024)))
	if m.SizeBytes == 0 || m.Problem != "" && m.Width == 0 {
		return r, nil // nothing else can be measured
	}
	r.add("resolution", m.Width == frameWidth && m.Height == frameHeight, fmt.Sprintf("кадр %dx%d, потрібно %dx%d", m.Width, m.Height, frameWidth, frameHeight))
	// The measured value is compared without rounding: 60.99 s does not qualify for rewards.
	r.add("duration", m.DurationSec >= l.MinSec && m.DurationSec <= l.MaxSec, fmt.Sprintf("тривалість %.2f с, межі %.0f–%.0f с", m.DurationSec, l.MinSec, l.MaxSec))
	r.audio(m)
	r.picture(m)
	cues, last := speechCues(subs)
	if m.HasAudio {
		startGap := math.Abs(m.AudioStart - m.VideoStart)
		endGap := math.Abs(m.VideoStart + m.VideoSec - m.AudioStart - m.AudioSec)
		r.add("sync", m.AudioSec > 0 && m.VideoSec > 0 && math.Abs(m.AudioSec-m.VideoSec) <= streamGapSec && startGap <= 0.12 && endGap <= streamGapSec,
			fmt.Sprintf("A/V %.3f / %.3f с, розбіжність на початку %.3f с і в кінці %.3f с", m.AudioSec, m.VideoSec, startGap, endGap))
		expected := max(last, l.ExpectedSec)
		end := min(m.AudioSec+m.AudioStart, m.VideoSec+m.VideoStart)
		r.add("tail", end+0.12 >= expected && end+streamGapSec >= m.DurationSec, fmt.Sprintf("фінал %.3f с, очікується щонайменше %.3f с", end, max(expected, m.DurationSec)))
	}
	r.add("subtitles", cues > 0, fmt.Sprintf("реплік у субтитрах: %d", cues))
	return r, nil
}

func (r *Report) audio(m validator.Media) {
	switch {
	case !m.HasAudio:
		r.add("audio", false, "немає аудіодоріжки")
	case m.PeakDB == nil:
		r.add("audio", false, "аудіодоріжка порожня або повністю німа")
	case *m.PeakDB < minPeakDB || m.MeanDB != nil && *m.MeanDB < minMeanDB:
		r.add("audio", false, fmt.Sprintf("звук надто тихий, пік %.1f дБ", *m.PeakDB))
	default:
		r.add("audio", true, fmt.Sprintf("пік %.1f дБ", *m.PeakDB))
	}
}

func (r *Report) picture(m validator.Media) {
	r.add("opening", m.OpeningBlackSec < 0.45, fmt.Sprintf("чорний екран на старті %.2f с", m.OpeningBlackSec))
	r.add("freeze", !m.Frozen, fmt.Sprintf("зависання кадру ≥1 с · %t", m.Frozen))
	r.add("picture", m.Width > 0 && m.BlackSec <= m.DurationSec*maxBlackPart, fmt.Sprintf("чорний екран %.2f с", m.BlackSec))
}
func (r *Report) add(name string, ok bool, detail string) {
	r.Checks = append(r.Checks, Check{name, ok, detail})
	if !ok {
		r.Reasons = append(r.Reasons, detail)
	}
}

// speechCues counts burned-in speech captions. The hook overlay alone does not make subtitles.
func speechCues(path string) (int, float64) {
	var last float64
	raw, err := os.ReadFile(path)
	if err != nil {
		return 0, 0
	}
	n := 0
	for _, line := range strings.Split(string(raw), "\n") {
		event, ok := strings.CutPrefix(strings.TrimSpace(line), "Dialogue:")
		if !ok {
			continue
		}
		// Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text
		fields := strings.SplitN(event, ",", 10)
		if len(fields) == 10 && strings.TrimSpace(fields[3]) != "Hook" && strings.TrimSpace(fields[9]) != "" {
			var h, m int
			var sec float64
			if _, err := fmt.Sscanf(strings.TrimSpace(fields[2]), "%d:%d:%f", &h, &m, &sec); err != nil {
				continue
			}
			last = max(last, float64(3600*h+60*m)+sec)
			n++
		}
	}
	return n, last
}

func either(problem, detail string) string {
	if problem != "" {
		return problem
	}
	return detail
}
