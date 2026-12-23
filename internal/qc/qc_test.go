package qc

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"farms/internal/db"
	"farms/internal/monetize"
	"farms/internal/toolchain"
	"farms/internal/validator"
)

const subs = "[Events]\nDialogue: 1,0:00:00.00,0:00:03.50,Hook,,0,0,0,,Why?\r\nDialogue: 0,0:00:00.00,0:00:01.00,Default,,0,0,0,,{\\kf20}One, two\r\n"

func limits(preset string) Limits {
	p := monetize.PresetFor(preset)
	return Limits{Name: p.ID, MinSec: p.MinVideoSec, MaxSec: p.MaxVideoSec}
}

func files(t *testing.T, size int, ass string) (video, subtitles string) {
	t.Helper()
	dir := t.TempDir()
	video, subtitles = filepath.Join(dir, "video.mp4"), filepath.Join(dir, "subs.ass")
	for path, raw := range map[string][]byte{video: make([]byte, size), subtitles: []byte(ass)} {
		if err := os.WriteFile(path, raw, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return video, subtitles
}

func TestInspect(t *testing.T) {
	const stereo = `{"codec_type":"audio"}`
	for _, tc := range []struct {
		name, preset, size, audio, log, ass string
		sec                                 float64
		bytes                               int
		reason                              string // empty = PASSED
	}{
		{name: "short", sec: 38},
		{name: "rewards", preset: monetize.Rewards70, sec: 61},
		{name: "rewards below a minute", preset: monetize.Rewards70, sec: 60.99, reason: "60.99"},
		{name: "rewards video in a short slot", sec: 71, reason: "тривалість"},
		{name: "too short", sec: 9, reason: "тривалість"},
		{name: "landscape", sec: 38, size: `"width":1920,"height":1080`, reason: "1920x1080"},
		{name: "low resolution", sec: 38, size: `"width":720,"height":1280`, reason: "720x1280"},
		{name: "no audio stream", sec: 38, audio: " ", reason: "немає аудіодоріжки"},
		{name: "digital silence", sec: 38, log: "max_volume: -inf dB", reason: "німа"},
		{name: "quiet", sec: 38, log: "mean_volume: -61.0 dB\nmax_volume: -44.0 dB", reason: "тихий"},
		{name: "black screen", sec: 38, log: "black_duration:20.5\nmax_volume: -1.0 dB", reason: "чорний екран"},
		{name: "half-second opening", sec: 38, log: "black_start:0 black_end:0.5 black_duration:0.5\nmax_volume: -1.0 dB", reason: "на старті"},
		{name: "late black", sec: 38, log: "black_start:2.5 black_end:3 black_duration:0.5\nmax_volume: -1.0 dB"},
		{name: "freeze at end", sec: 38, log: "lavfi.freezedetect.freeze_start: 36.0\nmax_volume: -1.0 dB", reason: "зависання"},
		{name: "clipped cue", sec: 38, ass: strings.Replace(subs, "01.00", "38.50", 1), reason: "фінал"},
		{name: "hook without captions", sec: 38, ass: strings.Split(subs, "\r\n")[0], reason: "субтитрах: 0"},
		{name: "empty file", sec: 38, bytes: -1, reason: "порожній"},
		{name: "tiny file", sec: 38, bytes: 1000, reason: "файл 0 КБ"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pick := func(v, fallback string) string {
				if v == "" {
					return fallback
				}
				return strings.TrimSpace(v)
			}
			streams := []string{`{"codec_type":"video",` + pick(tc.size, `"width":1080,"height":1920`) + `}`}
			if a := pick(tc.audio, stereo); a != "" {
				streams = append(streams, a)
			}
			for i := range streams {
				streams[i] = strings.TrimSuffix(streams[i], "}") + fmt.Sprintf(`,"duration":"%.2f"}`, tc.sec)
			}
			probe := fmt.Sprintf(`{"streams":[%s],"format":{"duration":"%.2f"}}`, strings.Join(streams, ","), tc.sec)
			size := tc.bytes
			if size == 0 {
				size = 600 * 1024
			}
			video, ass := files(t, max(size, 0), pick(tc.ass, subs))
			run := func(_ context.Context, name string, _ ...string) (string, error) {
				if name == "ffprobe" {
					return probe, nil
				}
				return pick(tc.log, "mean_volume: -17.0 dB\nmax_volume: -1.0 dB") + "\nI: -16.3 LUFS", nil
			}
			r, err := Inspect(context.Background(), run, video, ass, limits(tc.preset), time.Now())
			if err != nil {
				t.Fatal(err)
			}
			got := strings.Join(r.Reasons, "; ")
			if tc.reason == "" && (r.Status() != db.QCPassed || got != "") || tc.reason != "" && (r.Status() != db.QCFailed || !strings.Contains(got, tc.reason)) {
				t.Fatalf("%s: %q, expected %q", r.Status(), got, tc.reason)
			}
		})
	}
}

func TestInspectMissingTool(t *testing.T) {
	video, ass := files(t, 600*1024, subs)
	run := func(context.Context, string, ...string) (string, error) { return "", exec.ErrNotFound }
	if _, err := Inspect(context.Background(), run, video, ass, limits(""), time.Now()); err == nil {
		t.Fatal("a missing ffprobe must be retried, not reported as a bad video")
	}
}

// Real files: one good video, the same video cut too short and one without sound.
func TestInspectRealMedia(t *testing.T) {
	layout := toolchain.Resolve(filepath.Join("..", ".."))
	ffmpeg, _, err := layout.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg is not installed")
	}
	run := func(ctx context.Context, name string, args ...string) (string, error) {
		path, _, err := layout.LookPath(name)
		if err != nil {
			return "", err
		}
		out, err := exec.CommandContext(ctx, path, args...).CombinedOutput()
		return string(out), err
	}
	_, ass := files(t, 1, subs)
	for _, tc := range []struct {
		name, sound, sec, reason string
	}{
		{"good", "sine=frequency=300", "21", ""},
		{"black", "sine=frequency=300", "21", "на старті"},
		{"freeze", "sine=frequency=300", "21", "зависання"},
		{"short audio", "sine=frequency=300:duration=20", "21", "A/V"},
		{"short video", "sine=frequency=300", "21", "A/V"},
		{"short", "sine=frequency=300", "6", "тривалість"},
		{"silent", "anullsrc=r=48000:cl=stereo", "21", "аудіо|звук"},
		{"no audio", "", "21", "немає аудіодоріжки"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "video.mp4")
			args := []string{"-y", "-loglevel", "error", "-f", "lavfi", "-i", "testsrc2=s=1080x1920:r=30"}
			switch tc.name {
			case "black":
				args[len(args)-1] += ",drawbox=color=black:t=fill:enable='lt(t,0.5)'"
			case "freeze":
				args[len(args)-1] += ",trim=duration=19,tpad=stop_mode=clone:stop_duration=2"
			case "short video":
				args[len(args)-1] += ":duration=20"
			}
			if tc.sound != "" {
				args = append(args, "-f", "lavfi", "-i", tc.sound, "-c:a", "aac")
			}
			args = append(args, "-t", tc.sec, "-c:v", "libx264", "-preset", "ultrafast", "-pix_fmt", "yuv420p", path)
			if out, err := exec.Command(ffmpeg, args...).CombinedOutput(); err != nil {
				t.Fatalf("%v %s", err, out)
			}
			r, err := Inspect(context.Background(), validator.RunFunc(run), path, ass, limits(""), time.Now())
			if err != nil {
				t.Fatal(err)
			}
			found := tc.reason == "" && len(r.Reasons) == 0
			for _, want := range strings.Split(tc.reason, "|") {
				found = found || want != "" && strings.Contains(strings.Join(r.Reasons, ";"), want)
			}
			if !found || len(r.Reasons) > 1 && tc.reason != "A/V" {
				t.Fatalf("reasons %q, expected %q", r.Reasons, tc.reason)
			}
			if tc.name == "good" && (r.Measure == nil || r.Measure.LUFS == nil || *r.Measure.LUFS > -5 || *r.Measure.LUFS < -40 || r.Measure.Width != 1080) {
				t.Fatalf("a good file must carry its measured loudness for the dashboard: %+v", r.Measure)
			}
		})
	}
}
