package triage

import (
	"context"
	"errors"
	"strings"
	"testing"

	"farms/internal/models"
)

func TestProbeVideoAndDetectCrop(t *testing.T) {
	ctx := context.Background()
	run := func(_ context.Context, name string, _ ...string) (string, error) {
		switch name {
		case "ffprobe":
			return `{
  "streams": [
    {"codec_type": "video", "width": 1920, "height": 1080},
    {"codec_type": "audio"}
  ],
  "format": {"duration": "612.5"}
}`, nil
		case "ffmpeg":
			return "[Parsed_cropdetect_0 @ 000] x1:656 x2:1263 y1:0 y2:1079 w:608 h:1080 x:656 y:0 pts:0 crop=608:1080:656:0\n", nil
		default:
			return "", errors.New("unexpected binary")
		}
	}

	info, err := ProbeVideoFile(ctx, run, "probe.mp4")
	if err != nil {
		t.Fatalf("ProbeVideoFile failed: %v", err)
	}
	if info.Width != 1920 || info.Height != 1080 || !info.HasAudio || info.DurationSec != 612.5 {
		t.Fatalf("unexpected MediaInfo: %+v", info)
	}

	cw, ch, err := DetectActiveCrop(ctx, run, "probe.mp4", info.DurationSec)
	if err != nil {
		t.Fatalf("DetectActiveCrop failed: %v", err)
	}
	if cw != 608 || ch != 1080 {
		t.Fatalf("expected crop 608x1080, got %dx%d", cw, ch)
	}
	info.CropWidth = cw
	info.CropHeight = ch

	p, code, cErr := ClassifyMedia(info, 45)
	if cErr != nil || code != "" {
		t.Fatalf("unexpected ClassifyMedia error: code=%s err=%v", code, cErr)
	}
	if !p.Pillarboxed || p.Orientation != "9:16" || p.SourceType != "short_clean_vertical" {
		t.Fatalf("expected pillarboxed 9:16 classification, got %+v", p)
	}
}

func TestClassifyMediaCases(t *testing.T) {
	t.Run("long talking 16:9 passes", func(t *testing.T) {
		p, code, err := ClassifyMedia(MediaInfo{
			Width:       1920,
			Height:      1080,
			CropWidth:   1920,
			CropHeight:  1080,
			DurationSec: 600,
			HasAudio:    true,
		}, 45)
		if err != nil || code != "" {
			t.Fatalf("unexpected err: code=%s err=%v", code, err)
		}
		if p.SourceType != "long_talking" || p.Orientation != "16:9" || p.Pillarboxed {
			t.Fatalf("unexpected passport: %+v", p)
		}
	})

	t.Run("rejects live stream without audio or over max duration", func(t *testing.T) {
		if _, code, err := ClassifyMedia(MediaInfo{IsLive: true, Width: 1920, Height: 1080, DurationSec: 100, HasAudio: true}, 45); err == nil || code != models.CoreErrInvalidMedia {
			t.Fatalf("live stream: code=%s err=%v, want INVALID_MEDIA", code, err)
		}
		if _, code, err := ClassifyMedia(MediaInfo{Width: 1920, Height: 1080, DurationSec: 200, HasAudio: false}, 45); err == nil || code != models.CoreErrInvalidMedia {
			t.Fatalf("no audio: code=%s err=%v, want INVALID_MEDIA", code, err)
		}
		if _, code, err := ClassifyMedia(MediaInfo{Width: 1920, Height: 1080, DurationSec: 3600, HasAudio: true}, 45); err == nil || code != models.CoreErrUnsupportedSource {
			t.Fatalf("over duration: code=%s err=%v, want UNSUPPORTED_SOURCE", code, err)
		}
	})
}

func TestEvaluateSpeechFiltering(t *testing.T) {
	base := Passport{SourceType: "long_talking", Orientation: "16:9", DurationSec: 120, HasAudio: true}

	// Only hallucinations and high no_speech_prob segments -> rejected as no_speech_visual.
	noisy := []TranscriptSegment{
		{Text: "Дякую за перегляд! Субтитри зробив хтось", NoSpeechProb: 0.1},
		{Text: "thank you for watching please subscribe", NoSpeechProb: 0.2},
		{Text: "так так так так так так", NoSpeechProb: 0.1},
		{Text: strings.Repeat("word ", 50), NoSpeechProb: 0.85},
	}
	pNoisy, code, err := EvaluateSpeech(base, "uk", noisy, 30)
	if err == nil || code != models.CoreErrUnsupportedSource || pNoisy.SourceType != "no_speech_visual" {
		t.Fatalf("expected no_speech_visual rejection, got p=%+v code=%s err=%v", pNoisy, code, err)
	}

	// Genuine speech >= 30 words and >= 15 wpm -> passes.
	real := []TranscriptSegment{
		{Text: strings.Repeat("інвестиції бізнес стратегія розвиток ", 10), NoSpeechProb: 0.05},
	}
	pOK, codeOK, errOK := EvaluateSpeech(base, "uk", real, 30)
	if errOK != nil || codeOK != "" || pOK.HasSpeech == nil || !*pOK.HasSpeech || pOK.CleanWordCount != 40 {
		t.Fatalf("expected valid speech pass, got p=%+v code=%s err=%v", pOK, codeOK, errOK)
	}
}
