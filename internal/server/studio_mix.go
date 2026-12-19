package server

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"net/http"
	"os"
	"os/exec"
	"sync"
	"time"

	"farms/internal/toolchain"
)

// Keep one short soundtrack, so opening the inspector and then the studio
// doesn't decode the same export twice. Never keep a source file open.
type mixCache struct {
	mu    sync.Mutex
	path  string
	info  os.FileInfo
	track *mixTrack
}

type mixTrack struct {
	wav   []byte
	peaks []float64
	ms    int64
}

func (s *Server) soundtrack(ctx context.Context, video string) (*mixTrack, error) {
	path, err := s.safeProjectPath(video)
	if err != nil {
		return nil, err
	}
	c := &s.mix
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() == 0 {
		return nil, os.ErrNotExist
	}
	if c.track != nil && c.path == path && c.info.ModTime().Equal(info.ModTime()) && c.info.Size() == info.Size() && os.SameFile(info, c.info) {
		return c.track, nil
	}
	layout := toolchain.Resolve(s.opts.Root)
	bin, _, err := layout.LookPath("ffmpeg")
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	// Factory outputs MP4. Limit the preview to 240 seconds (11.52 MB of mono PCM).
	cmd := exec.CommandContext(ctx, bin, "-nostdin", "-v", "error", "-protocol_whitelist", "file,pipe", "-f", "mov", "-i", path,
		"-map", "0:a:0", "-vn", "-t", "240", "-ac", "1", "-ar", "24000", "-f", "s16le", "-")
	cmd.Env = layout.Env(nil)
	pcm, err := cmd.Output()
	if err != nil {
		return nil, err
	}
	track, err := mixWAV(pcm)
	if err != nil {
		return nil, err
	}
	c.path, c.info, c.track = path, info, track
	return track, nil
}

// A seekable WAV needs sizes up front. FFmpeg writes unknown sizes to stdout.
func mixWAV(pcm []byte) (*mixTrack, error) {
	const rate = 24000
	if len(pcm) < rate*2/1000 || len(pcm)%2 != 0 || len(pcm) > rate*2*240 {
		return nil, errors.New("невалідний звук відео")
	}
	data := make([]byte, 44+len(pcm))
	copy(data, "RIFF")
	binary.LittleEndian.PutUint32(data[4:], uint32(len(data)-8))
	copy(data[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(data[16:], 16)
	binary.LittleEndian.PutUint16(data[20:], 1)
	binary.LittleEndian.PutUint16(data[22:], 1)
	binary.LittleEndian.PutUint32(data[24:], rate)
	binary.LittleEndian.PutUint32(data[28:], rate*2)
	binary.LittleEndian.PutUint16(data[32:], 2)
	binary.LittleEndian.PutUint16(data[34:], 16)
	copy(data[36:], "data")
	binary.LittleEndian.PutUint32(data[40:], uint32(len(pcm)))
	copy(data[44:], pcm)
	peaks, ms, err := pcmPeaks(data, peakBuckets)
	if err != nil {
		return nil, err
	}
	return &mixTrack{wav: data, peaks: peaks, ms: ms}, nil
}

func (s *Server) serveMix(w http.ResponseWriter, r *http.Request, video string) {
	track, err := s.soundtrack(r.Context(), video)
	if err != nil {
		http.Error(w, "audio not found", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "audio/wav")
	w.Header().Set("Cache-Control", "private, no-store")
	http.ServeContent(w, r, "mix.wav", time.Time{}, bytes.NewReader(track.wav))
}
