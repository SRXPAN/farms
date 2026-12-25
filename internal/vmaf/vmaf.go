// Package vmaf compares the farm's video encoders on the same montage (OSS #8): each encoder
// re-encodes one master with the renderer's settings, then libvmaf scores it against the master.
// It is a measuring tool only; without a true reference VMAF never rejects a video on its own.
package vmaf

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

// Result is one encoder on one master.
type Result struct {
	Encoder string  `json:"encoder"`
	Seconds float64 `json:"seconds"`
	Bytes   int64   `json:"bytes"`
	VMAF    float64 `json:"vmaf"`
	Error   string  `json:"error,omitempty"`
}

// EncoderArgs are the renderer's settings (multi_scene.py build_command), so the comparison
// measures what the farm actually ships.
func EncoderArgs(enc string) []string {
	if enc == "libx264" {
		return []string{"-c:v", "libx264", "-preset", "veryfast", "-crf", "21"}
	}
	return []string{"-c:v", enc, "-b:v", "5M"}
}

// Compare encodes master with every encoder inside workdir and scores the results.
func Compare(ctx context.Context, ffmpeg, master, workdir string, encoders []string) ([]Result, error) {
	if _, err := os.Stat(master); err != nil {
		return nil, fmt.Errorf("мастер-файл недоступний: %w", err)
	}
	if err := os.MkdirAll(workdir, 0o755); err != nil {
		return nil, err
	}
	abs, err := filepath.Abs(master)
	if err != nil {
		return nil, err
	}
	out := make([]Result, 0, len(encoders))
	for _, enc := range encoders {
		r := Result{Encoder: enc}
		name := "enc_" + enc + ".mp4"
		args := append([]string{"-hide_banner", "-loglevel", "error", "-y", "-i", abs, "-an"}, EncoderArgs(enc)...)
		args = append(args, "-pix_fmt", "yuv420p", name)
		start := time.Now()
		if msg, err := run(ctx, ffmpeg, workdir, args...); err != nil {
			r.Error = "кодер недоступний або впав: " + firstLine(msg)
			out = append(out, r)
			continue
		}
		r.Seconds = time.Since(start).Seconds()
		if st, err := os.Stat(filepath.Join(workdir, name)); err == nil {
			r.Bytes = st.Size()
		}
		if r.VMAF, err = score(ctx, ffmpeg, workdir, name, abs); err != nil {
			r.Error = err.Error()
		}
		out = append(out, r)
	}
	return out, nil
}

// score runs libvmaf with a relative log path: the filter argument cannot carry a Windows drive.
func score(ctx context.Context, ffmpeg, workdir, dist, ref string) (float64, error) {
	const logName = "vmaf.json"
	_ = os.Remove(filepath.Join(workdir, logName))
	graph := "[0:v]setpts=PTS-STARTPTS[d];[1:v]setpts=PTS-STARTPTS[r];[d][r]libvmaf=log_fmt=json:log_path=" + logName
	if msg, err := run(ctx, ffmpeg, workdir, "-hide_banner", "-loglevel", "error", "-i", dist, "-i", ref,
		"-lavfi", graph, "-f", "null", "-"); err != nil {
		return 0, errors.New("libvmaf не виконався: " + firstLine(msg))
	}
	raw, err := os.ReadFile(filepath.Join(workdir, logName))
	if err != nil {
		return 0, err
	}
	var log struct {
		Pooled struct {
			VMAF struct {
				Mean float64 `json:"mean"`
			} `json:"vmaf"`
		} `json:"pooled_metrics"`
	}
	if err := json.Unmarshal(raw, &log); err != nil {
		return 0, err
	}
	return log.Pooled.VMAF.Mean, nil
}

func run(ctx context.Context, bin, dir string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func firstLine(s string) string {
	for i, c := range s {
		if c == '\n' || c == '\r' {
			return s[:i]
		}
	}
	return s
}
