package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"farms/internal/db"
	"farms/internal/pipeline"
)

const (
	revisionFormat = 2
	revisionVideo  = "video.mp4"
	revisionCover  = "cover.jpg"
)

// revisionCopied is the moment between the copy and the last look at the base. Tests change the video here.
var revisionCopied = func() {}

// revisionNames are the only files a kept version may hold.
var revisionNames = []string{revisionVideo, revisionCover, "subs.ass", "subs.srt", "subs.vtt", "narration.wav", "narration.mp3", "words.json", "voice_checkpoint.json"}

type revisionFile struct {
	Name string `json:"name"`
	Size int64  `json:"size"`
	Sum  string `json:"sha256"`
}

// variantRevisionRecord describes one kept version. The first format had no fingerprints and no fields of the base,
// so such a copy cannot come back as a whole.
type variantRevisionRecord struct {
	Format    int             `json:"format"`
	ID        string          `json:"id"`
	VariantID string          `json:"variant_id"`
	CreatedAt string          `json:"created_at"`
	Actor     string          `json:"actor"`
	Summary   string          `json:"summary"`
	HasVideo  bool            `json:"has_video"`
	HasSRT    bool            `json:"has_srt"`
	Draft     bool            `json:"draft"`
	Files     []revisionFile  `json:"files"`
	Row       *db.RevisionRow `json:"row,omitempty"`
}

// broken says why a kept version cannot come back. An empty answer means every file is in its place.
func (rec variantRevisionRecord) broken(dir string) string {
	switch {
	case rec.Format != revisionFormat || rec.Row == nil:
		return "копію зробила попередня версія програми, у ній немає всіх частин ролика"
	case !rec.HasVideo && !rec.Draft:
		return "у копії немає готового відео"
	}
	video := false
	for _, f := range rec.Files {
		info, err := os.Stat(filepath.Join(dir, f.Name))
		if !slices.Contains(revisionNames, f.Name) || err != nil || !info.Mode().IsRegular() || info.Size() != f.Size {
			return "у копії бракує файлів або їх змінено"
		}
		video = video || f.Name == revisionVideo
	}
	if video != rec.HasVideo {
		return "у копії бракує файлів або їх змінено"
	}
	return ""
}

func (s *Server) variantRevDir(id string) string {
	return filepath.Join(s.opts.Root, "data", "revisions", id)
}

func (s *Server) readRevision(id, rev string) (variantRevisionRecord, error) {
	var rec variantRevisionRecord
	raw, err := os.ReadFile(filepath.Join(s.variantRevDir(id), rev, "meta.json"))
	if err != nil {
		return rec, err
	}
	if err := json.Unmarshal(raw, &rec); err != nil {
		return rec, err
	}
	if rec.ID != rev || rec.VariantID != id {
		return rec, errors.New("копія належить іншому ролику")
	}
	return rec, nil
}

// revisions lists the kept versions, the newest first.
func (s *Server) revisions(id string) ([]variantRevisionRecord, error) {
	entries, err := os.ReadDir(s.variantRevDir(id))
	if errors.Is(err, fs.ErrNotExist) {
		return []variantRevisionRecord{}, nil
	}
	if err != nil {
		return nil, err
	}
	out := []variantRevisionRecord{}
	for _, e := range entries {
		if !e.IsDir() || !strings.HasPrefix(e.Name(), "rev_") {
			continue
		}
		if rec, err := s.readRevision(id, e.Name()); err == nil {
			out = append(out, rec)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID > out[j].ID })
	return out, nil
}

// revisionSources finds the files of the present version. A file that is not there is simply absent, everything
// found has to be copied.
func (s *Server) revisionSources(ctx context.Context, v db.VariantView, row db.RevisionRow) map[string]string {
	found := map[string]string{}
	add := func(name, path string) {
		if s.available(path) {
			found[name], _ = s.safeProjectPath(path)
		}
	}
	add(revisionVideo, s.mediaPath(ctx, v, row.Video, revisionVideo))
	add(revisionCover, s.mediaPath(ctx, v, row.Cover, revisionCover))
	video := found[revisionVideo]
	if video == "" {
		return found
	}
	for _, name := range revisionNames[2:7] {
		add(name, filepath.Join(filepath.Dir(video), name))
	}
	for _, path := range pipeline.KeptVoice(s.workdir(v)) {
		add(filepath.Base(path), path)
	}
	return found
}

func (s *Server) workdir(v db.VariantView) string {
	return filepath.Join(s.opts.Root, "temp", v.SourceID, v.ID)
}

// keepRevision copies the present version aside. The copy gets its name only when every part of it is on the disk
// and nobody has changed the video meanwhile. The same version is not kept twice.
func (s *Server) keepRevision(ctx context.Context, id, actor, summary string) (variantRevisionRecord, db.RevisionRow, error) {
	var none variantRevisionRecord
	row, err := s.opts.Store.RevisionRow(ctx, id)
	if err != nil {
		return none, row, err
	}
	v, err := s.opts.Store.GetVariantView(ctx, id)
	if err != nil {
		return none, row, err
	}
	now := time.Now().UTC()
	rec := variantRevisionRecord{Format: revisionFormat, ID: fmt.Sprintf("rev_%d", now.UnixNano()), VariantID: id, CreatedAt: now.Format(time.RFC3339),
		Actor: actor, Summary: summary, Draft: row.Draft(), Files: []revisionFile{}, Row: &row}
	home := s.variantRevDir(id)
	if err := os.MkdirAll(home, 0o755); err != nil {
		return none, row, err
	}
	tmp, err := os.MkdirTemp(home, "new-")
	if err != nil {
		return none, row, err
	}
	defer os.RemoveAll(tmp)
	sources := s.revisionSources(ctx, v, row)
	for _, name := range revisionNames {
		from := sources[name]
		if from == "" {
			continue
		}
		f := revisionFile{Name: name}
		if f.Sum, err = fileSum(from); err == nil {
			err = copyFileExclusive(from, filepath.Join(tmp, name), f.Sum)
		}
		if err != nil {
			return none, row, fmt.Errorf("%s: %w", name, err)
		}
		info, err := os.Stat(filepath.Join(tmp, name))
		if err != nil {
			return none, row, err
		}
		f.Size = info.Size()
		rec.Files = append(rec.Files, f)
		rec.HasVideo = rec.HasVideo || name == revisionVideo
		rec.HasSRT = rec.HasSRT || strings.HasPrefix(name, "subs.")
	}
	revisionCopied()
	after, err := s.opts.Store.RevisionRow(ctx, id)
	if err != nil {
		return none, row, err
	}
	if after.UpdatedAt != row.UpdatedAt || after.Script != row.Script || after.Video != row.Video || after.Cover != row.Cover {
		return none, row, db.ErrRevisionChanged
	}
	kept, err := s.revisions(id)
	if err != nil {
		return none, row, err
	}
	for _, old := range kept {
		if sameRevision(old, rec) && old.broken(filepath.Join(home, old.ID)) == "" {
			return old, row, nil
		}
	}
	meta, err := json.Marshal(rec)
	if err == nil {
		err = writeBytesExclusive(filepath.Join(tmp, "meta.json"), meta)
	}
	if err == nil {
		err = os.Rename(tmp, filepath.Join(home, rec.ID))
	}
	if err != nil {
		return none, row, err
	}
	return rec, row, nil
}

// maxRevisions versions of one video stay on the disk. A finished video takes tens of megabytes, so the number shows
// beside the list and the oldest copies leave first.
const maxRevisions = 10

// pruneRevisions takes away the copies past the limit and the halves a crash left behind. It runs only after a new
// copy has been written whole, never while a kept version is coming back.
func (s *Server) pruneRevisions(id string, now time.Time) error {
	home := s.variantRevDir(id)
	kept, err := s.revisions(id)
	if err != nil {
		return err
	}
	var failed []error
	for _, old := range kept[min(maxRevisions, len(kept)):] {
		failed = append(failed, os.RemoveAll(filepath.Join(home, old.ID)))
	}
	entries, err := os.ReadDir(home)
	for _, e := range entries {
		if info, infoErr := e.Info(); infoErr == nil && e.IsDir() && strings.HasPrefix(e.Name(), "new-") && now.Sub(info.ModTime()) > 24*time.Hour {
			failed = append(failed, os.RemoveAll(filepath.Join(home, e.Name())))
		}
	}
	return errors.Join(append(failed, err)...)
}

func sameRevision(a, b variantRevisionRecord) bool {
	x, xErr := json.Marshal([]any{a.Format, a.Draft, a.Files, a.Row})
	y, yErr := json.Marshal([]any{b.Format, b.Draft, b.Files, b.Row})
	return xErr == nil && yErr == nil && string(x) == string(y)
}

// unpackRevision puts a kept version into a new folder beside the present files and checks every fingerprint.
func (s *Server) unpackRevision(rec variantRevisionRecord, workdir string) (string, error) {
	from := filepath.Join(s.variantRevDir(rec.VariantID), rec.ID)
	if why := rec.broken(from); why != "" {
		return "", errors.New(why)
	}
	if err := os.MkdirAll(workdir, 0o755); err != nil {
		return "", err
	}
	dir := filepath.Join(workdir, fmt.Sprintf("rev_%d", time.Now().UnixNano()))
	if err := os.Mkdir(dir, 0o755); err != nil {
		return "", err
	}
	for _, f := range rec.Files {
		if err := copyFileExclusive(filepath.Join(from, f.Name), filepath.Join(dir, f.Name), f.Sum); err != nil {
			_ = os.RemoveAll(dir)
			return "", fmt.Errorf("файл %s у копії пошкоджено", f.Name)
		}
	}
	return dir, nil
}
