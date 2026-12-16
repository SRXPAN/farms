package server

import (
	"context"
	"os"
	"path/filepath"
	"time"

	"farms/internal/db"
	"farms/internal/models"
)

// The guard may have retired the files of an old publication. A non-empty
// database path alone does not mean that a browser can play the asset.
func (s *Server) available(path string) bool {
	if path == "" {
		return false
	}
	full, err := s.safeProjectPath(path)
	if err != nil {
		return false
	}
	info, err := os.Stat(full)
	return err == nil && info.Mode().IsRegular() && info.Size() > 0
}

type variantPreview struct {
	db.VariantView
	Video bool `json:"has_video"`
	Cover bool `json:"has_cover"`
	Subs  bool `json:"has_subs"`
}

func (s *Server) preview(v db.VariantView) variantPreview {
	video := deref(v.VideoPath)
	p := variantPreview{VariantView: v, Video: s.available(video), Cover: s.available(deref(v.CoverPath))}
	p.Subs = p.Video && s.available(filepath.Join(filepath.Dir(video), "subs.ass"))
	return p
}

type shotPreview struct {
	db.TopicShot
	Video bool `json:"has_video"`
	Thumb bool `json:"has_thumb"`
}

// One read for the whole topics screen. The browser only needs IDs, never
// file paths or the full shot library for every topic.
func (s *Server) topicPreviews(ctx context.Context) (map[string][]string, error) {
	out := make(map[string][]string)
	rows, err := s.opts.Store.Reader().QueryContext(ctx, `
SELECT topic_id, id, thumb_path FROM (
 SELECT topic_id, id, thumb_path,
 row_number() OVER (PARTITION BY topic_id ORDER BY created_at DESC, id) AS pos
 FROM topic_shots WHERE is_clean=1 AND coalesce(thumb_path,'')<>''
) WHERE pos<=4 ORDER BY topic_id, pos`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var topic, id, path string
		if err := rows.Scan(&topic, &id, &path); err != nil {
			return nil, err
		}
		if models.IsValidSafeID(id) && s.available(path) {
			out[topic] = append(out[topic], id)
		}
	}
	return out, rows.Err()
}

type snapshotInfo struct {
	At   time.Time `json:"at"`
	Size int64     `json:"bytes"`
}

// Never expose paths, partial copies, symlinks or arbitrary directory entries.
func recentSnapshots(root string) []snapshotInfo {
	out := []snapshotInfo{}
	dir := filepath.Join(root, "backups")
	if info, err := os.Lstat(dir); err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return out
	}
	files, err := os.ReadDir(dir)
	if err != nil {
		return out
	}
	for i := len(files) - 1; i >= 0 && len(out) < 5; i-- {
		f := files[i]
		at, err := time.Parse("factory_20060102_150405.db", f.Name())
		if err != nil || !f.Type().IsRegular() {
			continue
		}
		if info, err := f.Info(); err == nil && info.Mode().IsRegular() && info.Size() > 0 {
			out = append(out, snapshotInfo{at, info.Size()})
		}
	}
	return out
}
