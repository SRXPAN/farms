package validator

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func writeBigVideo(t *testing.T, bytesLen int) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "video.mp4")
	if err := os.WriteFile(p, make([]byte, bytesLen), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func mockProbeRunner(probeJSON, volOutput string) RunFunc {
	return func(_ context.Context, name string, _ ...string) (string, error) {
		switch name {
		case "ffprobe":
			return probeJSON, nil
		case "ffmpeg":
			return volOutput, nil
		default:
			return "", errors.New("unexpected command")
		}
	}
}

func TestValidateVideoPassAndFailures(t *testing.T) {
	ctx := context.Background()
	goodPath := writeBigVideo(t, 600*1024)
	goodProbe := `{"streams":[{"codec_type":"video","width":1080,"height":1920},{"codec_type":"audio"}],"format":{"duration":"32.4"}}`
	goodVol := "[Parsed_volumedetect_0] n_samples: 1500000\n[Parsed_volumedetect_0] max_volume: -14.2 dB\n"

	rep, err := ValidateVideo(ctx, mockProbeRunner(goodProbe, goodVol), goodPath, Options{})
	if err != nil {
		t.Fatalf("expected healthy 9:16 video to pass, got %v", err)
	}
	if rep.Width != 1080 || rep.Height != 1920 || rep.MaxVolumeDB != -14.2 {
		t.Fatalf("unexpected report: %+v", rep)
	}

	t.Run("small file <= 500KB fails", func(t *testing.T) {
		small := writeBigVideo(t, 100*1024)
		if _, err := ValidateVideo(ctx, mockProbeRunner(goodProbe, goodVol), small, Options{}); !errors.Is(err, ErrInvalidMedia) {
			t.Errorf("want ErrInvalidMedia for small file, got %v", err)
		}
	})

	t.Run("missing audio stream fails", func(t *testing.T) {
		noAudio := `{"streams":[{"codec_type":"video","width":1080,"height":1920}],"format":{"duration":"30.0"}}`
		if _, err := ValidateVideo(ctx, mockProbeRunner(noAudio, goodVol), goodPath, Options{}); !errors.Is(err, ErrInvalidMedia) {
			t.Errorf("want ErrInvalidMedia for missing audio, got %v", err)
		}
	})

	t.Run("16:9 horizontal aspect fails", func(t *testing.T) {
		horiz := `{"streams":[{"codec_type":"video","width":1920,"height":1080},{"codec_type":"audio"}],"format":{"duration":"30.0"}}`
		if _, err := ValidateVideo(ctx, mockProbeRunner(horiz, goodVol), goodPath, Options{}); !errors.Is(err, ErrInvalidMedia) {
			t.Errorf("want ErrInvalidMedia for 16:9 video, got %v", err)
		}
	})

	t.Run("too short or too long fails", func(t *testing.T) {
		short := `{"streams":[{"codec_type":"video","width":1080,"height":1920},{"codec_type":"audio"}],"format":{"duration":"10.0"}}`
		if _, err := ValidateVideo(ctx, mockProbeRunner(short, goodVol), goodPath, Options{}); !errors.Is(err, ErrInvalidMedia) {
			t.Errorf("want ErrInvalidMedia for 10s video, got %v", err)
		}
		long := `{"streams":[{"codec_type":"video","width":1080,"height":1920},{"codec_type":"audio"}],"format":{"duration":"75.0"}}`
		if _, err := ValidateVideo(ctx, mockProbeRunner(long, goodVol), goodPath, Options{}); !errors.Is(err, ErrInvalidMedia) {
			t.Errorf("want ErrInvalidMedia for 75s video, got %v", err)
		}
	})

	t.Run("silent audio fails", func(t *testing.T) {
		silentInf := "[Parsed_volumedetect_0] max_volume: -inf dB\n"
		if _, err := ValidateVideo(ctx, mockProbeRunner(goodProbe, silentInf), goodPath, Options{}); !errors.Is(err, ErrInvalidMedia) {
			t.Errorf("want ErrInvalidMedia for -inf dB, got %v", err)
		}
		silentLow := "[Parsed_volumedetect_0] max_volume: -80.0 dB\n"
		if _, err := ValidateVideo(ctx, mockProbeRunner(goodProbe, silentLow), goodPath, Options{}); !errors.Is(err, ErrInvalidMedia) {
			t.Errorf("want ErrInvalidMedia for -80 dB, got %v", err)
		}
	})
}
