package vmaf

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func ffmpegFor(t *testing.T) string {
	t.Helper()
	local := filepath.Join("..", "..", "tools", "ffmpeg", "ffmpeg.exe")
	if _, err := os.Stat(local); err == nil {
		return local
	}
	if p, err := exec.LookPath("ffmpeg"); err == nil {
		return p
	}
	t.Skip("ffmpeg required")
	return ""
}

// The same montage encoded by libx264 scores high against its master; an unknown encoder is
// reported per row instead of stopping the comparison.
func TestCompareScoresEncoders(t *testing.T) {
	ff, err := filepath.Abs(ffmpegFor(t))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	master := filepath.Join(dir, "master.mp4")
	if out, err := exec.Command(ff, "-hide_banner", "-loglevel", "error", "-f", "lavfi", "-i", "testsrc2=s=320x568:d=2:r=30",
		"-c:v", "libx264", "-crf", "4", "-pix_fmt", "yuv420p", master).CombinedOutput(); err != nil {
		t.Fatal(string(out))
	}
	res, err := Compare(context.Background(), ff, master, filepath.Join(dir, "work"), []string{"libx264", "no_such_encoder"})
	if err != nil || len(res) != 2 {
		t.Fatal(res, err)
	}
	if res[0].Error != "" || res[0].VMAF < 80 || res[0].Bytes <= 0 || res[0].Seconds <= 0 {
		t.Fatalf("libx264: %+v", res[0])
	}
	if res[1].Error == "" {
		t.Fatalf("an unknown encoder must be reported: %+v", res[1])
	}
}
