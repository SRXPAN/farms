package dupes

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func scanFixture(t *testing.T) (string, []File) {
	t.Helper()
	ff, dir := ffmpegFor(t), t.TempDir()
	orig := makeClip(t, ff, dir, "orig.mp4", "-f", "lavfi", "-i", "mandelbrot=s=480x270:r=24", "-t", "4", "-pix_fmt", "yuv420p")
	files := []File{
		{Item: Item{Kind: "video", ID: "orig", Path: orig}},
		{Item: Item{Kind: "video", ID: "trimmed", Path: makeClip(t, ff, dir, "trimmed.mp4",
			"-ss", "0.3", "-i", orig, "-t", "3.2", "-vf", "scale=320:180", "-c:v", "libx264", "-crf", "28")}},
		{Item: Item{Kind: "video", ID: "other", Path: makeClip(t, ff, dir, "other.mp4",
			"-f", "lavfi", "-i", "life=s=480x270:r=24:mold=10:ratio=0.3", "-t", "4", "-pix_fmt", "yuv420p")}},
		{Item: Item{Kind: "video", ID: "still1", Path: makeClip(t, ff, dir, "still1.mp4",
			"-f", "lavfi", "-i", "color=black:s=480x270:r=24", "-t", "3", "-pix_fmt", "yuv420p")}},
		{Item: Item{Kind: "video", ID: "still2", Path: makeClip(t, ff, dir, "still2.mp4",
			"-f", "lavfi", "-i", "color=black:s=320x180:r=24", "-t", "4", "-pix_fmt", "yuv420p")}},
	}
	broken := filepath.Join(dir, "broken.mp4")
	if err := os.WriteFile(broken, []byte("not a video"), 0o600); err != nil {
		t.Fatal(err)
	}
	return ff, append(files, File{Item: Item{Kind: "video", ID: "broken", Path: broken}})
}

// Both methods find the silent trimmed copy only, never pair black clips, and keep every file. One
// unreadable file does not move the rest of the run to the other method.
func TestScanUsesOneMethodAndCachesIt(t *testing.T) {
	ff, files := scanFixture(t)
	cache := t.TempDir()
	for _, m := range []Method{MethodSignature, MethodDHash} {
		if m == MethodSignature && !HasSignatureFilter(context.Background(), ff) {
			continue
		}
		o := Options{FFmpeg: ff, CacheDir: cache, MinFrames: 8, forceDHash: m == MethodDHash}
		for pass, cached := range []int{0, 5} { // the broken file is never cached
			start := time.Now()
			r, err := Scan(context.Background(), files, o)
			if err != nil {
				t.Fatal(err)
			}
			if r.Method != m || r.Checked != 3 || r.Uniform != 2 || r.Skipped != 1 || r.Pending != 0 || r.Cached != cached {
				t.Fatalf("%s pass %d: %+v", m, pass, r)
			}
			if len(r.Pairs) != 1 || r.Pairs[0].A.ID != "orig" || r.Pairs[0].B.ID != "trimmed" {
				t.Fatalf("%s: only orig ~ trimmed: %+v", m, r.Pairs)
			}
			t.Log(m, pass, time.Since(start), r.Pairs[0].Matches, r.Pairs[0].Frames)
		}
	}
	for _, f := range files {
		if _, err := os.Stat(f.Path); err != nil {
			t.Fatal("report only:", err)
		}
	}
}

// A spent budget returns promptly with the unread files counted, not reported as clean.
func TestScanBudgetLeavesPending(t *testing.T) {
	ff, files := scanFixture(t)
	r, err := Scan(context.Background(), files, Options{FFmpeg: ff, MinFrames: 8, Budget: time.Nanosecond})
	if err != nil || r.Pending != len(files) || r.Checked != 0 {
		t.Fatalf("%+v %v", r, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Scan(ctx, files, Options{FFmpeg: ff}); err == nil {
		t.Fatal("a canceled scan is not a report")
	}
}
