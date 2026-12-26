package dupes

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
	"time"
)

const (
	maxFiles = 1000
	workers  = 2
)

// File is a scan input. A zero Duration is read from the file.
type File struct {
	Item
	Duration float64
}

// Options bounds one scan.
type Options struct {
	FFmpeg, FFprobe string
	CacheDir        string // empty = no cache
	MinFrames       int
	Budget          time.Duration // whole scan
	FileTimeout     time.Duration // one file
	Progress        func(done, total int)

	forceDHash bool
}

// Report is the outcome of a scan. Pending files were not reached within the limits; descriptors of
// the finished ones stay in the cache, so the next scan continues from there.
type Report struct {
	Method  Method `json:"method"`
	Checked int    `json:"checked"`
	Skipped int    `json:"skipped"` // unreadable or missing
	Uniform int    `json:"uniform"` // still pictures, nothing to compare
	Pending int    `json:"pending"`
	Cached  int    `json:"cached"`
	Pairs   []Pair `json:"pairs"`
}

// Scan compares files with a single method: the FFmpeg signature, or dHash for all of them when this
// FFmpeg has no such filter or cannot run it on any file.
func Scan(ctx context.Context, files []File, o Options) (Report, error) {
	if o.FFmpeg == "" {
		return Report{}, errors.New("ffmpeg не знайдено")
	}
	if o.Budget <= 0 {
		o.Budget = 10 * time.Minute
	}
	if o.FileTimeout <= 0 {
		o.FileTimeout = 90 * time.Second
	}
	o.MinFrames = max(4, o.MinFrames)
	limited, cancel := context.WithTimeout(ctx, o.Budget)
	defer cancel()
	method := MethodDHash
	if !o.forceDHash && HasSignatureFilter(limited, o.FFmpeg) {
		method = MethodSignature
	}
	r, err := scan(ctx, limited, method, files, o)
	if err == nil && method == MethodSignature && r.Checked+r.Uniform == 0 && r.Skipped > 0 && limited.Err() == nil {
		return scan(ctx, limited, MethodDHash, files, o)
	}
	return r, err
}

func scan(parent, ctx context.Context, m Method, files []File, o Options) (Report, error) {
	r := Report{Method: m, Pairs: []Pair{}}
	total := len(files)
	if len(files) > maxFiles {
		files = files[:maxFiles]
	}
	prints := map[Item][]Frame{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	done := 0
	queue := make(chan File)
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for f := range queue {
				frames, cached, err := fingerprint(ctx, m, f, o)
				mu.Lock()
				if err != nil && ctx.Err() != nil {
					mu.Unlock()
					continue // interrupted, not broken: stays pending
				}
				done++
				if cached {
					r.Cached++
				}
				if err != nil {
					r.Skipped++
				} else if frames = m.informative(frames); frames == nil {
					r.Uniform++
				} else {
					prints[f.Item] = frames
				}
				if o.Progress != nil {
					o.Progress(done, total)
				}
				mu.Unlock()
			}
		}()
	}
feed:
	for _, f := range files {
		select {
		case queue <- f:
		case <-ctx.Done():
			break feed
		}
	}
	close(queue)
	wg.Wait()
	if err := parent.Err(); err != nil {
		return r, err
	}
	r.Checked, r.Pending = len(prints), total-done
	pairs, err := find(parent, m, prints)
	r.Pairs = pairs
	return r, err
}

func fingerprint(ctx context.Context, m Method, f File, o Options) ([]Frame, bool, error) {
	ctx, cancel := context.WithTimeout(ctx, o.FileTimeout)
	defer cancel()
	key, err := contentKey(f.Path)
	if err != nil {
		return nil, false, err
	}
	cache := ""
	if o.CacheDir != "" {
		cache = filepath.Join(o.CacheDir, fmt.Sprintf("%s_%s_%d.fp", key, m, o.MinFrames))
		if frames, ok := loadFrames(cache); ok {
			return frames, true, nil
		}
	}
	if f.Duration <= 0 {
		if f.Duration, err = ProbeDuration(ctx, o.FFprobe, o.FFmpeg, f.Path); err != nil {
			return nil, false, err
		}
	}
	frames, err := extract(ctx, m, o.FFmpeg, f.Path, f.Duration, o.MinFrames)
	if err == nil && cache != "" {
		saveFrames(cache, frames) // a lost cache entry only costs time
	}
	return frames, false, err
}

// contentKey identifies a file by its size and three 1 MB pieces, so a multi-gigabyte donor is not
// read in full. A moved or renamed file keeps its key.
func contentKey(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() || info.Size() == 0 {
		return "", errors.New("порожній файл")
	}
	const piece = 1 << 20
	h := sha256.New()
	size := info.Size()
	fmt.Fprintf(h, "%d\n", size)
	for _, at := range []int64{0, max(0, size/2-piece/2), max(0, size-piece)} {
		if _, err := io.Copy(h, io.NewSectionReader(f, at, piece)); err != nil {
			return "", err
		}
	}
	return hex.EncodeToString(h.Sum(nil))[:40], nil
}

func loadFrames(path string) ([]Frame, bool) {
	raw, err := os.ReadFile(path)
	size := binary.Size(Frame{})
	if err != nil || len(raw) == 0 || len(raw)%size != 0 {
		return nil, false
	}
	frames := make([]Frame, len(raw)/size)
	return frames, binary.Read(bytes.NewReader(raw), binary.LittleEndian, frames) == nil
}

func saveFrames(path string, frames []Frame) {
	if os.MkdirAll(filepath.Dir(path), 0o700) != nil {
		return
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), "*.part")
	if err != nil {
		return
	}
	err = errors.Join(binary.Write(tmp, binary.LittleEndian, frames), tmp.Close())
	if err == nil {
		err = os.Rename(tmp.Name(), path)
	}
	if err != nil {
		_ = os.Remove(tmp.Name())
	}
}
