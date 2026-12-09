// Package triage classifies media donors by aspect ratio, cropdetect pillarboxing, duration, and speech density before heavy processing.
package triage

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"farms/internal/models"
)

// RunFunc abstracts subprocess execution for ffprobe and ffmpeg probes.
type RunFunc func(ctx context.Context, name string, args ...string) (string, error)

// MediaInfo holds container, stream, and cropdetect measurements for a donor file.
type MediaInfo struct {
	Width       int
	Height      int
	CropWidth   int
	CropHeight  int
	DurationSec float64
	HasAudio    bool
	IsLive      bool
}

// TranscriptSegment represents one transcribed speech segment used for density and hallucination filtering.
type TranscriptSegment struct {
	StartMs      int64
	EndMs        int64
	Text         string
	NoSpeechProb float64
}

// Passport summarizes donor media classification stored in sources.source_type and sources.triage_json.
type Passport struct {
	SourceType      string  `json:"source_type"`
	Orientation     string  `json:"orientation"`
	RawWidth        int     `json:"raw_width"`
	RawHeight       int     `json:"raw_height"`
	EffectiveWidth  int     `json:"effective_width"`
	EffectiveHeight int     `json:"effective_height"`
	Pillarboxed     bool    `json:"pillarboxed"`
	DurationSec     float64 `json:"duration_sec"`
	HasAudio        bool    `json:"has_audio"`
	HasSpeech       *bool   `json:"has_speech,omitempty"`
	Language        string  `json:"language,omitempty"`
	CleanWordCount  int     `json:"clean_word_count,omitempty"`
	WordsPerMin     float64 `json:"words_per_min,omitempty"`
}

var cropLineRe = regexp.MustCompile(`crop=(\d+):(\d+):(\d+):(\d+)`)

var hallucinationPhrases = []string{
	"thank you for watching",
	"thanks for watching",
	"subtitles by",
	"amara.org",
	"дякую за перегляд",
	"субтитри",
	"підписуйтесь",
	"dziękuję za oglądanie",
	"napisy",
	"gracias por ver",
	"subtítulos",
}

// ProbeVideoFile inspects video/audio streams and duration via ffprobe JSON output.
func ProbeVideoFile(ctx context.Context, run RunFunc, videoPath string) (MediaInfo, error) {
	out, err := run(ctx, "ffprobe",
		"-v", "quiet",
		"-print_format", "json",
		"-show_format",
		"-show_streams",
		videoPath,
	)
	if err != nil {
		return MediaInfo{}, fmt.Errorf("ffprobe %s: %w (%s)", videoPath, err, strings.TrimSpace(out))
	}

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
	if err := json.Unmarshal([]byte(out), &parsed); err != nil {
		return MediaInfo{}, fmt.Errorf("некоректний JSON від ffprobe: %w", err)
	}

	var info MediaInfo
	var streamDur string
	for _, st := range parsed.Streams {
		switch st.CodecType {
		case "video":
			if info.Width == 0 && st.Width > 0 && st.Height > 0 {
				info.Width = st.Width
				info.Height = st.Height
			}
			if streamDur == "" && st.Duration != "" {
				streamDur = st.Duration
			}
		case "audio":
			info.HasAudio = true
		}
	}

	rawDur := strings.TrimSpace(parsed.Format.Duration)
	if rawDur == "" {
		rawDur = strings.TrimSpace(streamDur)
	}
	if rawDur != "" {
		if d, pErr := strconv.ParseFloat(rawDur, 64); pErr == nil {
			info.DurationSec = d
		}
	}
	return info, nil
}

// DetectActiveCrop samples up to 3 frames with FFmpeg cropdetect to detect pillarboxed vertical content inside 16:9 frames.
func DetectActiveCrop(ctx context.Context, run RunFunc, videoPath string, durationSec float64) (cropW, cropH int, err error) {
	timestamps := []float64{0}
	if durationSec > 1 {
		timestamps = []float64{durationSec * 0.15, durationSec * 0.50, durationSec * 0.85}
	}

	var lastErr error
	var hadSuccess bool
	for _, ts := range timestamps {
		out, rErr := run(ctx, "ffmpeg",
			"-hide_banner",
			"-ss", fmt.Sprintf("%.3f", ts),
			"-i", videoPath,
			"-frames:v", "1",
			"-vf", "cropdetect=24:16:0",
			"-f", "null",
			"-",
		)
		if rErr != nil {
			lastErr = rErr
			continue
		}
		hadSuccess = true
		matches := cropLineRe.FindAllStringSubmatch(out, -1)
		for _, m := range matches {
			w, _ := strconv.Atoi(m[1])
			h, _ := strconv.Atoi(m[2])
			if w > cropW && h > 0 {
				cropW = w
				cropH = h
			}
		}
	}
	if !hadSuccess && lastErr != nil {
		return 0, 0, lastErr
	}
	return cropW, cropH, nil
}

// ClassifyMedia determines orientation, pillarboxing, and candidate source_type before heavy ML steps.
func ClassifyMedia(info MediaInfo, maxMinutes int) (Passport, models.CoreErrorCode, error) {
	p := Passport{
		RawWidth:        info.Width,
		RawHeight:       info.Height,
		EffectiveWidth:  info.Width,
		EffectiveHeight: info.Height,
		DurationSec:     info.DurationSec,
		HasAudio:        info.HasAudio,
	}

	if info.IsLive || info.DurationSec <= 0 {
		return p, models.CoreErrInvalidMedia, fmt.Errorf("невалідне джерело: is_live=%v, duration=%.2f", info.IsLive, info.DurationSec)
	}
	if maxMinutes > 0 && info.DurationSec > float64(maxMinutes*60) {
		return p, models.CoreErrUnsupportedSource, fmt.Errorf("тривалість %.0fs перевищує ліміт %d хв", info.DurationSec, maxMinutes)
	}
	if !info.HasAudio {
		return p, models.CoreErrInvalidMedia, fmt.Errorf("відсутня аудіодоріжка в джерелі")
	}
	if info.Width <= 0 || info.Height <= 0 {
		return p, models.CoreErrInvalidMedia, fmt.Errorf("некоректна роздільна здатність %dx%d", info.Width, info.Height)
	}

	if info.Width > info.Height && info.CropWidth > 0 && info.CropHeight > 0 {
		cropRatio := float64(info.CropWidth) / float64(info.CropHeight)
		if cropRatio <= 0.85 {
			p.Pillarboxed = true
			p.EffectiveWidth = info.CropWidth
			p.EffectiveHeight = info.CropHeight
		}
	}

	ratio := float64(p.EffectiveWidth) / float64(p.EffectiveHeight)
	switch {
	case ratio >= 1.2:
		p.Orientation = "16:9"
	case ratio <= 0.85:
		p.Orientation = "9:16"
	default:
		p.Orientation = "1:1"
	}

	switch {
	case p.Orientation == "16:9" && !p.Pillarboxed && info.DurationSec >= 120:
		p.SourceType = "long_talking"
	case p.Orientation == "9:16":
		p.SourceType = "short_clean_vertical"
	default:
		p.SourceType = "unsupported"
	}
	return p, "", nil
}

// EvaluateSpeech checks transcript speech density after filtering high no_speech_prob segments and Whisper hallucinations.
func EvaluateSpeech(p Passport, lang string, segments []TranscriptSegment, minWords int) (Passport, models.CoreErrorCode, error) {
	if minWords <= 0 {
		minWords = 30
	}

	cleanWords := 0
	for _, seg := range segments {
		if seg.NoSpeechProb >= 0.6 {
			continue
		}
		txt := strings.TrimSpace(seg.Text)
		if txt == "" || isHallucination(txt) {
			continue
		}
		cleanWords += len(strings.Fields(txt))
	}

	p.CleanWordCount = cleanWords
	if p.DurationSec > 0 {
		p.WordsPerMin = float64(cleanWords) / (p.DurationSec / 60.0)
	}

	if cleanWords < minWords || p.WordsPerMin < 15.0 {
		hasSpeech := false
		p.HasSpeech = &hasSpeech
		p.SourceType = "no_speech_visual"
		return p, models.CoreErrUnsupportedSource, fmt.Errorf("недостатньо зв'язного мовлення (%d слів, %.1f слів/хв)", cleanWords, p.WordsPerMin)
	}

	hasSpeech := true
	p.HasSpeech = &hasSpeech
	p.Language = strings.TrimSpace(lang)
	return p, "", nil
}

func isHallucination(text string) bool {
	lower := strings.ToLower(strings.TrimSpace(text))
	for _, phrase := range hallucinationPhrases {
		if strings.Contains(lower, phrase) {
			return true
		}
	}
	fields := strings.Fields(lower)
	if len(fields) < 4 {
		return false
	}
	repeatRun := 1
	for i := 1; i < len(fields); i++ {
		if fields[i] == fields[i-1] {
			repeatRun++
			if repeatRun >= 4 {
				return true
			}
		} else {
			repeatRun = 1
		}
	}
	return false
}
