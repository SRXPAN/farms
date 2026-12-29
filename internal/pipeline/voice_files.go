package pipeline

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"farms/internal/db"
)

// voiceNames are the files of the narration a rebuild and the studio of the voice look for in the folder of a video.
var voiceNames = []string{"narration.wav", "narration.mp3", "words.json", voiceCheckpointFile}

// KeptVoice lists the narration with its timings when the three files still belong together, nothing otherwise.
func KeptVoice(workdir string) []string {
	raw, err := os.ReadFile(filepath.Join(workdir, voiceCheckpointFile))
	var c voiceCheckpoint
	if err != nil || json.Unmarshal(raw, &c) != nil {
		return nil
	}
	audio, words := strVal(c.Data, "audio_path"), strVal(c.Data, "words_path")
	audioSum, aErr := voiceFileSum(workdir, audio)
	wordsSum, wErr := voiceFileSum(workdir, words)
	if aErr != nil || wErr != nil || audioSum != c.Audio || wordsSum != c.Words {
		return nil
	}
	return []string{audio, words, filepath.Join(workdir, voiceCheckpointFile)}
}

// voiceSwapFile tells the next start about a swap that a power cut has stopped in the middle.
const voiceSwapFile = "voice_swap.json"

type voiceSwapNote struct {
	Variant string   `json:"variant"`
	Seen    string   `json:"seen"`  // the version of the video before the swap
	Had     []string `json:"had"`   // the files that were there
	Fresh   []string `json:"fresh"` // the files that come
	From    string   `json:"from"`  // the unpacked version
}

// VoiceSwap changes the kept narration of a video for the narration of another version.
type VoiceSwap struct {
	dir  string
	note voiceSwapNote
	open bool // the files are neither the old ones nor confirmed by the base
}

// renameFile is replaced by a test that stops the program between two steps.
var renameFile = os.Rename

// PrepareVoice copies the narration found in from beside the present one and changes nothing yet. seen is the version of
// the video in the base: after a crash it tells whether the base has switched.
func PrepareVoice(workdir, from, variant, seen string) (*VoiceSwap, error) {
	s := &VoiceSwap{dir: workdir, note: voiceSwapNote{Variant: variant, Seen: seen, From: from}}
	if err := os.MkdirAll(workdir, 0o755); err != nil {
		return nil, err
	}
	for _, name := range voiceNames {
		raw, err := os.ReadFile(filepath.Join(from, name))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err == nil {
			err = os.WriteFile(s.path(name, ".new"), raw, 0o600)
		}
		if err != nil {
			s.Close()
			return nil, err
		}
		s.note.Fresh = append(s.note.Fresh, name)
	}
	return s, nil
}

func (s *VoiceSwap) path(name, tail string) string { return filepath.Join(s.dir, name+tail) }

func (s *VoiceSwap) has(name, tail string) bool {
	_, err := os.Lstat(s.path(name, tail))
	return err == nil
}

// Apply takes the present narration away and puts the prepared one in its place. After an error call Undo.
func (s *VoiceSwap) Apply() error {
	for _, name := range voiceNames {
		if s.has(name, ".old") { // of an older program: it must not be taken for the present narration
			if err := os.Remove(s.path(name, ".old")); err != nil {
				return err
			}
		}
		if s.has(name, "") {
			s.note.Had = append(s.note.Had, name)
		}
	}
	raw, err := json.Marshal(s.note)
	if err != nil {
		return err
	}
	if err := writeSynced(s.path(voiceSwapFile, ""), raw); err != nil {
		return err
	}
	s.open = true
	for _, name := range s.note.Had {
		if err := renameFile(s.path(name, ""), s.path(name, ".old")); err != nil {
			return err
		}
	}
	for _, name := range s.note.Fresh {
		if err := renameFile(s.path(name, ".new"), s.path(name, "")); err != nil {
			return err
		}
	}
	return nil
}

// Undo brings the narration back as it was before Apply. It may be stopped and repeated at any step.
func (s *VoiceSwap) Undo() error {
	if !s.open {
		return nil
	}
	var bad error
	for _, name := range voiceNames {
		switch {
		case s.has(name, ".old"):
			bad = errors.Join(bad, os.Rename(s.path(name, ".old"), s.path(name, ""))) // replaces the one that came
		case !slices.Contains(s.note.Had, name) && slices.Contains(s.note.Fresh, name) && !s.has(name, ".new"):
			if err := os.Remove(s.path(name, "")); !errors.Is(err, fs.ErrNotExist) {
				bad = errors.Join(bad, err)
			}
		}
	}
	s.open = bad != nil
	return bad
}

// Done tells that the base has switched to the other version.
func (s *VoiceSwap) Done() { s.open = false }

// Close removes what the swap has left behind. A swap that could not be undone keeps everything for the next start.
func (s *VoiceSwap) Close() {
	if s.open {
		return
	}
	for _, name := range voiceNames {
		_ = os.Remove(s.path(name, ".new"))
		_ = os.Remove(s.path(name, ".old"))
	}
	_ = os.Remove(s.path(voiceSwapFile, ""))
}

// RecoverVoice ends the swaps that a power cut has stopped: the narration follows the version the base holds. A swap of a
// living process runs inside a write transaction, so this one never sees the middle of it.
func RecoverVoice(ctx context.Context, store *db.Store, root string) error {
	notes, err := filepath.Glob(filepath.Join(root, "temp", "*", "*", voiceSwapFile))
	var bad error
	for _, path := range notes {
		bad = errors.Join(bad, store.WithWriteTx(ctx, func(c *sql.Conn) error {
			s := &VoiceSwap{dir: filepath.Dir(path), open: true}
			raw, err := os.ReadFile(path)
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			if err != nil {
				return err
			}
			var present string
			if err := json.Unmarshal(raw, &s.note); err != nil {
				return err
			}
			err = c.QueryRowContext(ctx, "SELECT updated_at FROM variants WHERE id=?", s.note.Variant).Scan(&present)
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return err
			}
			if present == s.note.Seen {
				if err := s.Undo(); err != nil {
					return err
				}
				if filepath.Dir(s.note.From) == s.dir && strings.HasPrefix(filepath.Base(s.note.From), "rev_") {
					_ = os.RemoveAll(s.note.From) // unpacked for nothing
				}
			}
			s.Done()
			s.Close()
			return nil
		}))
	}
	return errors.Join(err, bad)
}

func writeSynced(path string, raw []byte) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(raw)
	return errors.Join(err, f.Sync(), f.Close())
}
