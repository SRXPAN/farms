package dupes

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// FrameSignature holds one frame's MPEG-7 ternary spatial descriptor (380 symbols: 0, 1, or 2).
type FrameSignature []uint8

const (
	// MaxSigDiffRatio is the maximum symbol mismatch fraction for two MPEG-7 frames to match.
	MaxSigDiffRatio = 0.25
	sigFileName     = "sig.xml"
)

var (
	reSigFilter = regexp.MustCompile(`(?m)\bsignature\b\s+N->V`)
	reDuration  = regexp.MustCompile(`Duration:\s*(\d+):(\d+):(\d+(?:\.\d+)?)`)
)

// HasSignatureFilter reports whether the ffmpeg binary exposes the video-only MPEG-7 signature filter.
func HasSignatureFilter(ctx context.Context, ffmpeg string) bool {
	if ffmpeg == "" {
		return false
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, ffmpeg, "-hide_banner", "-filters").Output()
	if err != nil {
		return false
	}
	return reSigFilter.Match(out)
}

type mpeg7Doc struct {
	Frames []string `xml:"DescriptionUnit>Descriptor>VideoSignatureRegion>VideoFrame>FrameSignature"`
}

// ExtractSignatures runs FFmpeg's video-only MPEG-7 signature filter (-an) and parses frame descriptors.
// Audio is always stripped so silent topic shots behave identically to audio-bearing videos.
func ExtractSignatures(ctx context.Context, ffmpeg, path string) ([]FrameSignature, error) {
	absPath, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	tmpDir, err := os.MkdirTemp("", "dupes_sig_*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmpDir)

	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, ffmpeg, "-hide_banner", "-loglevel", "error",
		"-i", absPath, "-an",
		"-vf", "signature=format=xml:filename="+sigFileName,
		"-f", "null", "-")
	cmd.Dir = tmpDir
	if out, err := cmd.CombinedOutput(); err != nil {
		return nil, errors.New("ffmpeg signature: " + strings.TrimSpace(string(out)))
	}
	xmlBytes, err := os.ReadFile(filepath.Join(tmpDir, sigFileName))
	if err != nil {
		return nil, err
	}
	return parseSignatureXML(xmlBytes)
}

func parseSignatureXML(data []byte) ([]FrameSignature, error) {
	var doc mpeg7Doc
	dec := xml.NewDecoder(bytes.NewReader(data))
	dec.CharsetReader = func(charset string, input io.Reader) (io.Reader, error) {
		switch strings.ToUpper(strings.TrimSpace(charset)) {
		case "ASCII", "US-ASCII", "UTF-8", "":
			return input, nil
		default:
			return nil, errors.New("unsupported xml charset: " + charset)
		}
	}
	if err := dec.Decode(&doc); err != nil {
		return nil, err
	}
	out := make([]FrameSignature, 0, len(doc.Frames))
	for _, raw := range doc.Frames {
		fields := strings.Fields(raw)
		if len(fields) == 0 {
			continue
		}
		sig := make(FrameSignature, len(fields))
		for i, f := range fields {
			v, err := strconv.Atoi(f)
			if err != nil {
				return nil, err
			}
			sig[i] = uint8(v)
		}
		out = append(out, sig)
	}
	if len(out) == 0 {
		return nil, errors.New("порожній MPEG-7 підпис")
	}
	return out, nil
}

// MatchSignatures counts how many frames of a have a near-identical MPEG-7 descriptor in b.
func MatchSignatures(a, b []FrameSignature, maxDiffRatio float64) int {
	if len(a) == 0 || len(b) == 0 {
		return 0
	}
	matched := 0
	for _, sa := range a {
		for _, sb := range b {
			n := min(len(sa), len(sb))
			if n == 0 {
				continue
			}
			maxDiff := int(math.Floor(float64(n) * maxDiffRatio))
			diff := 0
			for i := 0; i < n; i++ {
				if sa[i] != sb[i] {
					diff++
					if diff > maxDiff {
						break
					}
				}
			}
			if diff <= maxDiff {
				matched++
				break
			}
		}
	}
	return matched
}

// SignatureToHashes projects sampled MPEG-7 frames into 64-bit hashes compatible with Find.
// Each bit tests whether the sampled descriptor region carries a positive gradient (symbol == 2).
func SignatureToHashes(sigs []FrameSignature, frames int) []uint64 {
	if len(sigs) == 0 || frames <= 0 {
		return nil
	}
	count := min(frames, len(sigs))
	out := make([]uint64, 0, count)
	for i := 0; i < count; i++ {
		idx := i * len(sigs) / count
		sig := sigs[idx]
		if len(sig) == 0 {
			continue
		}
		var h uint64
		for b := 0; b < 64; b++ {
			h <<= 1
			if sig[b*len(sig)/64] == 2 {
				h |= 1
			}
		}
		out = append(out, h)
	}
	return out
}

// FingerprintWithFallback computes a video-only fingerprint: tries FFmpeg's MPEG-7 signature
// filter first when available, and safely falls back to the 64-bit dHash Fingerprint otherwise.
func FingerprintWithFallback(ctx context.Context, ffmpeg, path string, frames int, duration float64) ([]uint64, string, error) {
	if HasSignatureFilter(ctx, ffmpeg) {
		if sigs, err := ExtractSignatures(ctx, ffmpeg, path); err == nil {
			if h := SignatureToHashes(sigs, frames); len(h) > 0 && distinct(h)*2 >= len(h) {
				return h, "signature", nil
			}
		}
	}
	h, err := Fingerprint(ctx, ffmpeg, path, frames, duration)
	if err != nil {
		return nil, "", err
	}
	return h, "dhash", nil
}

// ProbeDuration returns a video's duration in seconds using ffprobe when available, else ffmpeg stderr.
func ProbeDuration(ctx context.Context, ffprobe, ffmpeg, path string) (float64, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	if ffprobe != "" {
		out, err := exec.CommandContext(ctx, ffprobe, "-v", "error", "-show_entries", "format=duration",
			"-of", "csv=p=0", path).Output()
		if err == nil {
			if d, perr := strconv.ParseFloat(strings.TrimSpace(string(out)), 64); perr == nil && d > 0 {
				return d, nil
			}
		}
	}
	var stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, ffmpeg, "-hide_banner", "-i", path)
	cmd.Stderr = &stderr
	_ = cmd.Run()
	m := reDuration.FindStringSubmatch(stderr.String())
	if len(m) != 4 {
		return 0, errors.New("не вдалося визначити тривалість")
	}
	hh, _ := strconv.ParseFloat(m[1], 64)
	mm, _ := strconv.ParseFloat(m[2], 64)
	ss, _ := strconv.ParseFloat(m[3], 64)
	d := hh*3600 + mm*60 + ss
	if d <= 0 {
		return 0, errors.New("некоректна тривалість")
	}
	return d, nil
}
