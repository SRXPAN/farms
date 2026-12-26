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

func makeClip(t *testing.T, ff, dir, name string, args ...string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	full := append([]string{"-nostdin", "-hide_banner", "-loglevel", "error"}, args...)
	if out, err := exec.Command(ff, append(full, "-an", p)...).CombinedOutput(); err != nil {
		t.Fatal(string(out))
	}
	return p
}

func TestFindComparesWithinKindOnly(t *testing.T) {
	frames := func(seed uint64) []Frame {
		out := make([]Frame, 6)
		for i := range out {
			out[i].Hi[0] = seed * (uint64(i) + 1) * 0x9E3779B97F4A7C15
		}
		return out
	}
	video, donor, other := Item{Kind: "video", ID: "a"}, Item{Kind: "source", ID: "a"}, Item{Kind: "video", ID: "b"}
	pairs, err := find(context.Background(), MethodDHash, map[Item][]Frame{video: frames(1), donor: frames(1), other: frames(1)[:5]})
	if err != nil || len(pairs) != 1 || pairs[0].A != video || pairs[0].B != other || pairs[0].Matches != 5 {
		t.Fatalf("%+v %v", pairs, err)
	}
	if MethodDHash.informative(make([]Frame, 8)) != nil {
		t.Fatal("black frames are not evidence")
	}
}
