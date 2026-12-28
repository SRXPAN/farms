package server

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"mime/multipart"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"farms/internal/validator"
)

// TestFirstRunOffline is the way of a new person with the real voice, montage and checks: no key, no text model, no
// stock and no paid call. The saved file is read again by ffprobe.
func TestFirstRunOffline(t *testing.T) {
	if os.Getenv("FARMS_MEDIA_SMOKE") != "1" {
		t.Skip("set FARMS_MEDIA_SMOKE=1 to make the first video offline")
	}
	for _, c := range []struct {
		name, language string
		clips          int
	}{{"demonstration", "uk-UA", 0}, {"own clips", "en-US", 2}} {
		t.Run(c.name, func(t *testing.T) {
			t.Setenv("UV_OFFLINE", "1")
			t.Setenv("FFMPEG_ENCODER", "libx264")
			s, call := newcomer(t)
			root := s.opts.Root
			if err := os.RemoveAll(filepath.Join(root, "config")); err != nil {
				t.Fatal(err)
			}
			layout := soakRoot(t, root)
			ffmpeg, _, err := layout.LookPath("ffmpeg")
			if err != nil {
				t.Fatal(err)
			}
			call("PUT", "", map[string]any{"pc_seen": true}, 200)
			if v := call("POST", "/brand", map[string]any{"name": "Перший", "language": c.language}, 200); v.Step != "material" {
				t.Fatal(v.Step)
			}
			for i := range c.clips {
				file := filepath.Join(t.TempDir(), "clip.mp4")
				if out, err := exec.Command(ffmpeg, "-v", "error", "-f", "lavfi", "-i", fmt.Sprintf("testsrc2=s=720x1280:r=30:d=9,hue=h=%d", 90*i),
					"-c:v", "libx264", "-pix_fmt", "yuv420p", file).CombinedOutput(); err != nil {
					t.Fatalf("%v %s", err, out)
				}
				s.sendClip(t, file)
			}
			sample := firstRunSample(c.language)
			call("PUT", "", map[string]any{"title": sample[0], "text": sample[1]}, 200)
			started := time.Now()
			call("POST", "/make", map[string]any{}, 202)
			for end := started.Add(5 * time.Minute); s.run.isRunning(); time.Sleep(100 * time.Millisecond) {
				if time.Now().After(end) {
					t.Fatal("the montage hangs")
				}
			}
			v := call("GET", "", nil, 200)
			if v.Video == nil || v.Video.State != "ready" || len(v.Clips) != c.clips {
				t.Fatalf("%+v %+v", v.Video, s.run.snapshot())
			}
			v = call("POST", "/save", map[string]any{}, 200)
			m, err := validator.Probe(context.Background(), func(ctx context.Context, name string, args ...string) (string, error) {
				bin, _, err := layout.LookPath(name)
				if err != nil {
					return "", err
				}
				out, err := exec.CommandContext(ctx, bin, args...).CombinedOutput()
				return string(out), err
			}, v.Saved)
			if err != nil || m.Problem != "" || !m.HasAudio || m.Width != 1080 || m.Height != 1920 || m.MeanDB == nil || *m.MeanDB < -50 ||
				m.VideoSec < 20 || math.Abs(m.VideoSec-m.AudioSec) > 0.1 {
				t.Fatalf("%+v %v", m, err)
			}
			if srt, err := os.ReadFile(strings.TrimSuffix(v.Saved, ".mp4") + ".srt"); err != nil || !strings.Contains(string(srt), "-->") {
				t.Error("no subtitles beside the video", err)
			}
			var paid int
			if err := s.opts.Store.Reader().QueryRow("SELECT (SELECT count(*) FROM llm_usage)+(SELECT count(*) FROM llm_reservations)").Scan(&paid); err != nil || paid != 0 {
				t.Error("a model was asked:", paid, err)
			}
			t.Logf("%s: %.1f s of video in %.0f s", c.name, m.VideoSec, time.Since(started).Seconds())
		})
	}
}

func (s *Server) sendClip(t *testing.T, file string) {
	t.Helper()
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	_ = form.WriteField("own", "1")
	part, _ := form.CreateFormFile("file", filepath.Base(file))
	_, _ = part.Write(raw)
	_ = form.Close()
	req := httptest.NewRequest("POST", "/api/first-run/clips", &body)
	req.Host = "127.0.0.1:8080"
	req.Header.Set("X-Factory-UI", "1")
	req.Header.Set("Content-Type", form.FormDataContentType())
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	var v firstRunView
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil || rec.Code != 201 || len(v.Shots) == 0 {
		t.Fatal(rec.Code, rec.Body)
	}
}
