package dupes

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func ffmpegFor(t *testing.T) string {
	t.Helper()
	if p, err := filepath.Abs(filepath.Join("..", "..", "tools", "ffmpeg", "ffmpeg.exe")); err == nil {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	if p, err := exec.LookPath("ffmpeg"); err == nil {
		return p
	}
	t.Skip("ffmpeg required")
	return ""
}

// A re-encoded, downscaled copy matches its original; a different video does not.
func TestFindReportsReencodedCopy(t *testing.T) {
	ff := ffmpegFor(t)
	dir := t.TempDir()
	make := func(name string, args ...string) string {
		t.Helper()
		p := filepath.Join(dir, name)
		full := append([]string{"-hide_banner", "-loglevel", "error"}, args...)
		if out, err := exec.Command(ff, append(full, p)...).CombinedOutput(); err != nil {
			t.Fatal(string(out))
		}
		return p
	}
	orig := make("orig.mp4", "-f", "lavfi", "-i", "mandelbrot=s=640x360:r=30", "-t", "4", "-pix_fmt", "yuv420p")
	copyPath := make("copy.mp4", "-i", orig, "-vf", "scale=320:180", "-c:v", "libx264", "-crf", "30")
	other := make("other.mp4", "-f", "lavfi", "-i", "life=s=640x360:r=30:mold=10:ratio=0.3", "-t", "4", "-pix_fmt", "yuv420p")
	prints := map[Item][]uint64{}
	for id, p := range map[string]string{"orig": orig, "copy": copyPath, "other": other} {
		h, err := Fingerprint(context.Background(), ff, p, 8, 4)
		if err != nil || len(h) != 8 {
			t.Fatal(id, h, err)
		}
		prints[Item{Kind: "video", ID: id, Path: p}] = h
	}
	pairs := Find(prints)
	if len(pairs) != 1 || pairs[0].A.ID != "copy" || pairs[0].B.ID != "orig" {
		t.Fatalf("only the re-encoded copy is a duplicate: %+v", pairs)
	}
}
