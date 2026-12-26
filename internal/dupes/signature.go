package dupes

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	sampleEvery = 0.5 // seconds between sampled frames of a short file
	maxSamples  = 240 // longer files are sampled more sparsely
	longFile    = 600 // seconds; above this only key frames are decoded
	sigFileName = "sig.xml"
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
	return err == nil && reSigFilter.Match(out)
}

// extract describes sampled frames of one file. Audio is always dropped, so silent shots work too.
func extract(ctx context.Context, m Method, ffmpeg, path string, duration float64, minFrames int) ([]Frame, error) {
	if duration <= 0 {
		return nil, errors.New("невідома тривалість")
	}
	path, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	samples := min(maxSamples, max(minFrames, int(duration/sampleEvery)))
	args := []string{"-nostdin", "-hide_banner", "-loglevel", "error", "-threads", "2"}
	if duration > longFile {
		args = append(args, "-skip_frame", "nokey")
	}
	args = append(args, "-i", path, "-an", "-vf")
	rate := fmt.Sprintf("fps=%.6f,", float64(samples)/duration)
	if m == MethodDHash {
		out, err := exec.CommandContext(ctx, ffmpeg, append(args, rate+"scale=9:8:flags=area,format=gray",
			"-frames:v", strconv.Itoa(samples), "-f", "rawvideo", "-")...).Output()
		if err != nil {
			return nil, err
		}
		return dhashFrames(out)
	}
	tmp, err := os.MkdirTemp("", "dupes_sig_*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmp)
	cmd := exec.CommandContext(ctx, ffmpeg, append(args, rate+"scale=256:256,signature=format=xml:filename="+sigFileName, "-f", "null", "-")...)
	cmd.Dir = tmp
	if out, err := cmd.CombinedOutput(); err != nil {
		return nil, errors.New("ffmpeg signature: " + strings.TrimSpace(string(out)))
	}
	raw, err := os.ReadFile(filepath.Join(tmp, sigFileName))
	if err != nil {
		return nil, err
	}
	return parseSignatureXML(raw)
}

func dhashFrames(raw []byte) ([]Frame, error) {
	var out []Frame
	for ; len(raw) >= 72; raw = raw[72:] {
		var h uint64
		for y := 0; y < 8; y++ {
			for x := 0; x < 8; x++ {
				h <<= 1
				if raw[y*9+x] > raw[y*9+x+1] {
					h |= 1
				}
			}
		}
		out = append(out, Frame{Hi: [6]uint64{h}})
	}
	if len(out) == 0 {
		return nil, errors.New("кадри не прочитано")
	}
	return out, nil
}

func parseSignatureXML(data []byte) ([]Frame, error) {
	var doc struct {
		Frames []string `xml:"DescriptionUnit>Descriptor>VideoSignatureRegion>VideoFrame>FrameSignature"`
	}
	dec := xml.NewDecoder(bytes.NewReader(data))
	dec.CharsetReader = func(_ string, input io.Reader) (io.Reader, error) { return input, nil } // FFmpeg declares ASCII
	if err := dec.Decode(&doc); err != nil {
		return nil, err
	}
	out := make([]Frame, 0, len(doc.Frames))
	for _, raw := range doc.Frames {
		symbols := strings.Fields(raw)
		if len(symbols) != signatureSymbols {
			return nil, fmt.Errorf("MPEG-7: %d символів замість %d", len(symbols), signatureSymbols)
		}
		var f Frame
		for i, s := range symbols {
			switch s {
			case "0":
				f.Lo[i/64] |= 1 << (i % 64)
			case "1":
			case "2":
				f.Hi[i/64] |= 1 << (i % 64)
			default:
				return nil, errors.New("MPEG-7: невідомий символ")
			}
		}
		out = append(out, f)
	}
	if len(out) == 0 {
		return nil, errors.New("порожній MPEG-7 підпис")
	}
	return out, nil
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
	cmd := exec.CommandContext(ctx, ffmpeg, "-nostdin", "-hide_banner", "-i", path)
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
