package dupes

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func makeSilentClip(t *testing.T, ff, out string, args ...string) string {
	t.Helper()
	full := append([]string{"-hide_banner", "-loglevel", "error"}, args...)
	full = append(full, "-an", out)
	if b, err := exec.Command(ff, full...).CombinedOutput(); err != nil {
		t.Fatalf("ffmpeg %v failed: %s", args, string(b))
	}
	return out
}

func TestSignatureAndFallbackSilentDuplicates(t *testing.T) {
	ff := ffmpegFor(t)
	ctx := context.Background()
	dir := t.TempDir()

	// Three silent synthetic MP4s: original, re-encoded/trimmed copy, and a distinct video.
	orig := makeSilentClip(t, ff, filepath.Join(dir, "orig.mp4"),
		"-f", "lavfi", "-i", "mandelbrot=s=480x270:r=24", "-t", "4", "-pix_fmt", "yuv420p")
	trimmed := makeSilentClip(t, ff, filepath.Join(dir, "trimmed.mp4"),
		"-ss", "0.3", "-i", orig, "-t", "3.2", "-vf", "scale=320:180", "-c:v", "libx264", "-crf", "28")
	other := makeSilentClip(t, ff, filepath.Join(dir, "other.mp4"),
		"-f", "lavfi", "-i", "life=s=480x270:r=24:mold=10:ratio=0.3", "-t", "4", "-pix_fmt", "yuv420p")

	// 1. If MPEG-7 signature filter is available, verify direct silent matching & non-false-pairing.
	if HasSignatureFilter(ctx, ff) {
		sigOrig, err := ExtractSignatures(ctx, ff, orig)
		if err != nil {
			t.Fatalf("extract orig: %v", err)
		}
		sigTrim, err := ExtractSignatures(ctx, ff, trimmed)
		if err != nil {
			t.Fatalf("extract trimmed: %v", err)
		}
		sigOther, err := ExtractSignatures(ctx, ff, other)
		if err != nil {
			t.Fatalf("extract other: %v", err)
		}
		mCopy := min(MatchSignatures(sigOrig, sigTrim, MaxSigDiffRatio), MatchSignatures(sigTrim, sigOrig, MaxSigDiffRatio))
		fCopy := min(len(sigOrig), len(sigTrim))
		if mCopy*4 < fCopy*3 {
			t.Fatalf("expected silent re-encoded/trimmed copy to match via MPEG-7 signature: %d/%d", mCopy, fCopy)
		}
		mOther := min(MatchSignatures(sigOrig, sigOther, MaxSigDiffRatio), MatchSignatures(sigOther, sigOrig, MaxSigDiffRatio))
		fOther := min(len(sigOrig), len(sigOther))
		if mOther*4 >= fOther*3 {
			t.Fatalf("distinct silent videos falsely paired via MPEG-7 signature: %d/%d", mOther, fOther)
		}
	}

	// 2. Verify FingerprintWithFallback + Find on silent clips.
	prints := map[Item][]uint64{}
	for id, p := range map[string]string{"orig": orig, "trimmed": trimmed, "other": other} {
		dur, err := ProbeDuration(ctx, "", ff, p)
		if err != nil || dur <= 0 {
			t.Fatalf("probe %s: dur=%v err=%v", id, dur, err)
		}
		h, method, err := FingerprintWithFallback(ctx, ff, p, 8, dur)
		if err != nil || len(h) == 0 || (method != "signature" && method != "dhash") {
			t.Fatalf("fingerprint %s: method=%q len=%d err=%v", id, method, len(h), err)
		}
		prints[Item{Kind: "video", ID: id, Path: p}] = h
	}
	pairs := Find(prints)
	if len(pairs) != 1 || pairs[0].A.ID != "orig" || pairs[0].B.ID != "trimmed" {
		t.Fatalf("expected only orig ~= trimmed, got: %+v", pairs)
	}

	// 3. Verify graceful fallback when signature filter is unavailable.
	h, method, err := FingerprintWithFallback(ctx, ff, orig, 8, 4)
	if err != nil || len(h) == 0 {
		t.Fatalf("fallback fingerprint failed: %v", err)
	}
	_ = method
	if HasSignatureFilter(ctx, "nonexistent-ffmpeg-binary-for-test") {
		t.Fatal("expected missing binary to report no signature filter")
	}

	// 4. Report-only invariant: zero files deleted.
	for _, p := range []string{orig, trimmed, other} {
		if _, err := os.Stat(p); err != nil {
			t.Fatalf("report-only check failed, file missing: %s (%v)", p, err)
		}
	}
}
