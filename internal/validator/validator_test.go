package validator

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

const probeOK = `{"streams":[{"codec_type":"video","width":1080,"height":1920,"duration":"40.0"},{"codec_type":"audio"}],"format":{"duration":"40.03"}}`

func runner(probe, decode string, err error) RunFunc {
	return func(_ context.Context, name string, _ ...string) (string, error) {
		if name == "ffprobe" {
			return probe, nil
		}
		return decode, err
	}
}

func TestProbe(t *testing.T) {
	path := filepath.Join(t.TempDir(), "video.mp4")
	if err := os.WriteFile(path, []byte("mp4"), 0o644); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	log := "[blackdetect @ 0] black_start:0 black_end:2.5 black_duration:2.5\n[volumedetect] mean_volume: -17.2 dB\n[volumedetect] max_volume: -1.1 dB"
	m, err := Probe(ctx, runner(probeOK, log, nil), path)
	if err != nil || m.Problem != "" || m.Width != 1080 || m.DurationSec != 40.03 || m.VideoSec != 40 || !m.HasAudio ||
		*m.PeakDB != -1.1 || *m.MeanDB != -17.2 || m.BlackSec != 2.5 {
		t.Fatalf("%+v %v", m, err)
	}
	// Digital silence is printed as -inf and must not look like a level.
	if m, err = Probe(ctx, runner(probeOK, "max_volume: -inf dB", nil), path); err != nil || m.PeakDB != nil {
		t.Fatalf("%+v %v", m, err)
	}
	if m, err = Probe(ctx, runner("not json", "", nil), path); err != nil || m.Problem == "" {
		t.Fatalf("broken probe: %+v %v", m, err)
	}
	if m, err = Probe(ctx, nil, path+".missing"); err != nil || m.Problem == "" {
		t.Fatalf("missing file: %+v %v", m, err)
	}
	if m, err = Probe(ctx, runner(probeOK, "", &exec.ExitError{}), path); err != nil || m.Problem == "" {
		t.Fatalf("corrupt stream: %+v %v", m, err)
	}
}

func TestProbeKeepsEnvironmentErrors(t *testing.T) {
	path := filepath.Join(t.TempDir(), "video.mp4")
	_ = os.WriteFile(path, []byte("mp4"), 0o644)
	if _, err := Probe(context.Background(), runner(probeOK, "", exec.ErrNotFound), path); !errors.Is(err, exec.ErrNotFound) {
		t.Fatal("a missing ffmpeg says nothing about the video", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Probe(ctx, runner(probeOK, "", &exec.ExitError{}), path); !errors.Is(err, context.Canceled) {
		t.Fatal("shutdown is not a verdict", err)
	}
}
