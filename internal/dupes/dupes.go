// Package dupes finds copies among finished videos and long donor sources (OSS #9). It samples a
// few frames per file, takes a 64-bit difference hash of each and compares the sequences, so a
// re-encoded or slightly trimmed copy still matches. Report only: nothing is deleted, and audio is
// never used (topic shots are silent).
package dupes

import (
	"context"
	"errors"
	"fmt"
	"math/bits"
	"os/exec"
	"sort"
	"time"
)

// Item is one file to compare.
type Item struct {
	Kind string `json:"kind"` // video | source
	ID   string `json:"id"`
	Path string `json:"path"`
}

// Pair is a probable copy: Matches of Frames sampled frames have a near twin in the other file.
type Pair struct {
	A       Item `json:"a"`
	B       Item `json:"b"`
	Matches int  `json:"matches"`
	Frames  int  `json:"frames"`
}

// MaxDistance is the Hamming distance under which two frame hashes are the same picture.
const MaxDistance = 10

// Fingerprint samples frames evenly over the file and hashes each 9x8 grey thumbnail.
func Fingerprint(ctx context.Context, ffmpeg, path string, frames int, duration float64) ([]uint64, error) {
	if duration <= 0 {
		return nil, errors.New("невідома тривалість")
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	rate := float64(frames) / duration
	out, err := exec.CommandContext(ctx, ffmpeg, "-hide_banner", "-loglevel", "error", "-i", path, "-an",
		"-vf", fmt.Sprintf("fps=%.6f,scale=9:8:flags=area,format=gray", rate), "-frames:v", fmt.Sprint(frames),
		"-f", "rawvideo", "-").Output()
	if err != nil {
		return nil, err
	}
	var hashes []uint64
	for off := 0; off+72 <= len(out); off += 72 {
		var h uint64
		for y := 0; y < 8; y++ {
			for x := 0; x < 8; x++ {
				h <<= 1
				if out[off+y*9+x] > out[off+y*9+x+1] {
					h |= 1
				}
			}
		}
		hashes = append(hashes, h)
	}
	if len(hashes) == 0 {
		return nil, errors.New("кадри не прочитано")
	}
	return hashes, nil
}

// Matches counts frames of a that have a near twin anywhere in b (order-free, so a trimmed copy matches).
func Matches(a, b []uint64) int {
	n := 0
	for _, x := range a {
		for _, y := range b {
			if bits.OnesCount64(x^y) <= MaxDistance {
				n++
				break
			}
		}
	}
	return n
}

// Find compares every pair of the same kind and keeps those where most sampled frames match.
// Uniform frames (black, single colour) hash alike, so files with fewer than half distinct hashes
// are skipped instead of reported.
func Find(prints map[Item][]uint64) []Pair {
	items := make([]Item, 0, len(prints))
	for it, h := range prints {
		if distinct(h)*2 >= len(h) {
			items = append(items, it)
		}
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Kind+items[i].ID < items[j].Kind+items[j].ID })
	var out []Pair
	for i := range items {
		for j := i + 1; j < len(items); j++ {
			a, b := items[i], items[j]
			if a.Kind != b.Kind {
				continue
			}
			ha, hb := prints[a], prints[b]
			m := min(Matches(ha, hb), Matches(hb, ha))
			if frames := min(len(ha), len(hb)); m*4 >= frames*3 {
				out = append(out, Pair{A: a, B: b, Matches: m, Frames: frames})
			}
		}
	}
	return out
}

func distinct(h []uint64) int {
	seen := map[uint64]bool{}
	for _, x := range h {
		seen[x] = true
	}
	return len(seen)
}
