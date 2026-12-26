package validator

import (
	"context"
	"os/exec"
	"path/filepath"
	"testing"
)

// A block moves over a still picture the way a mascot does over a frozen shot.
func TestFreezeBehindTheMascotIsFound(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg required")
	}
	run := func(ctx context.Context, name string, args ...string) (string, error) {
		out, err := exec.CommandContext(ctx, name, args...).CombinedOutput()
		return string(out), err
	}
	for side, x := range map[string]string{"left": "10", "right": "130"} {
		video := filepath.Join(t.TempDir(), side+".mp4")
		if out, err := run(t.Context(), "ffmpeg", "-v", "error", "-f", "lavfi", "-i", "color=gray:s=270x480:r=30:d=3",
			"-f", "lavfi", "-i", "testsrc2=s=80x120:r=30:d=3", "-filter_complex", "[0][1]overlay="+x+":'150+20*sin(8*t)'",
			"-pix_fmt", "yuv420p", video); err != nil {
			t.Fatal(out, err)
		}
		for hostSide, want := range map[string]bool{"": false, side: true} {
			m, err := ProbeWithFreeze(t.Context(), run, video, 1, hostSide)
			if err != nil || m.Problem != "" || m.Frozen != want {
				t.Errorf("mascot %s, checked as %q: frozen %v, want %v (%v %s)", side, hostSide, m.Frozen, want, err, m.Problem)
			}
		}
	}
}
