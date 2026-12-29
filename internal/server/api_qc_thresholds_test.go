package server

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"farms/internal/db"
	"farms/internal/qc"
	"farms/internal/toolchain"
)

// Exercise the actual Studio PUT and FFmpeg path twice on the same local MP4.
// Fixtures have a 167 ms black start, a short freeze and a delayed audio stream.
func TestStudioThresholdsOnRealFile(t *testing.T) {
	layout := toolchain.Resolve(filepath.Join("..", ".."))
	ffmpeg, _, err := layout.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg not installed")
	}
	probe, _, err := layout.LookPath("ffprobe")
	if err != nil {
		t.Skip("ffprobe not installed")
	}
	t.Setenv("PATH", filepath.Dir(ffmpeg)+string(os.PathListSeparator)+filepath.Dir(probe)+string(os.PathListSeparator)+os.Getenv("PATH"))
	s, call, _, _ := workbench(t)
	root := s.opts.Root
	dir := filepath.Join(root, "temp", "quality")
	if err = os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	video := filepath.Join(dir, "video.mp4")
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	args := []string{"-hide_banner", "-loglevel", "error", "-f", "lavfi", "-i",
		"testsrc2=s=1080x1920:r=12:duration=20.25,drawbox=color=black:t=fill:enable='lt(t,0.16)',tpad=stop_mode=clone:stop_duration=0.75",
		"-itsoffset", "0.1", "-f", "lavfi", "-i", "sine=frequency=300:duration=20.9,volume=1.6", "-c:a", "aac",
		"-c:v", "libx264", "-preset", "ultrafast", "-pix_fmt", "yuv420p", video}
	if out, err := exec.CommandContext(ctx, ffmpeg, args...).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	if err = os.WriteFile(filepath.Join(dir, "subs.ass"), []byte("[Events]\nDialogue: 0,0:00:00.10,0:00:02.30,Default,,0,0,0,,A short line\n"), 0600); err != nil {
		t.Fatal(err)
	}
	id := seedVariantWithVideo(t, s.opts.Store, video)
	v, err := s.opts.Store.GetVariantView(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	check := func(u db.StudioU3) qc.Report {
		t.Helper()
		call("PUT", "/api/studio/u3", map[string]any{"brand_id": v.BrandID, "settings": u}, 200)
		out := call("POST", "/api/studio/qc-check", map[string]string{"brand_id": v.BrandID, "variant_id": id}, 200)
		var resp struct {
			Report qc.Report `json:"report"`
		}
		if err := json.Unmarshal([]byte(out), &resp); err != nil {
			t.Fatal(err)
		}
		if resp.Report.Thresholds.Freeze != u.QCFreezeSec || resp.Report.Thresholds.SyncMs != u.QCAVSyncMs {
			t.Fatalf("limits: %+v", resp.Report.Thresholds)
		}
		return resp.Report
	}
	u := db.DefaultStudioU3()
	base := check(u)
	// «Уся ферма» has no brand: the video itself knows it. Nothing chosen at all is said plainly.
	if out := call("POST", "/api/studio/qc-check", map[string]string{"variant_id": id}, 200); !strings.Contains(out, id) {
		t.Fatalf("a check without a brand: %s", out)
	}
	if out := call("POST", "/api/studio/qc-check", map[string]string{}, 400); !strings.Contains(out, "виберіть") {
		t.Fatalf("a check of nothing: %s", out)
	}
	if base.Status() != db.QCPassed || base.Measure == nil || base.Measure.LUFS == nil {
		t.Fatalf("baseline: %+v %+v", base, base.Measure)
	}
	u.QCBlackStartSec, u.QCFreezeSec, u.QCLUFSMin, u.QCAVSyncMs, u.QCDurMaxSec = 0.1, 0.5, -12, 40, 20
	strict := check(u)
	failed := map[string]bool{}
	for _, c := range strict.Checks {
		if !c.OK {
			failed[c.Name] = true
		}
	}
	for _, name := range []string{"opening", "freeze", "audio", "sync", "duration"} {
		if !failed[name] {
			t.Fatalf("unchanged %s: %+v %+v", name, strict, strict.Measure)
		}
	}
	if got, err := s.opts.Store.GetVariantView(ctx, id); err != nil || got.Status != v.Status || got.QCReport != v.QCReport {
		t.Fatal("preview mutated delivery state", err)
	}
}
