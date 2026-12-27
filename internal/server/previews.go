package server

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"time"

	"farms/internal/db"
	"farms/internal/models"
	"farms/internal/pipeline"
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
) WHERE pos<=16 ORDER BY topic_id, pos`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var topic, id, path string
		if err := rows.Scan(&topic, &id, &path); err != nil {
			return nil, err
		}
		if len(out[topic]) < 4 && models.IsValidSafeID(id) && s.available(path) {
			out[topic] = append(out[topic], id)
		}
	}
	return out, rows.Err()
}

type snapshotInfo struct {
	Name string    `json:"name,omitempty"`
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
			out = append(out, snapshotInfo{Name: f.Name(), At: at, Size: info.Size()})
		}
	}
	return out
}

type choiceMedia struct {
	Video bool `json:"has_video"`
	Thumb bool `json:"has_thumb"`
}

type storyPreview struct {
	pipeline.StoryEditor
	Media map[string]choiceMedia `json:"media"`
	Text  *pipeline.StoryText    `json:"text,omitempty"`
}

// Only expose availability for choices already approved by OpenStory. A gallery
// may survive an expired thumbnail or a file removed after the script was saved.
func (s *Server) storyPreview(ctx context.Context, editor pipeline.StoryEditor) (storyPreview, error) {
	ids := make([]string, 0, len(editor.Choices))
	for _, choice := range editor.Choices {
		ids = append(ids, choice.ID)
	}
	media, err := s.shotMedia(ctx, ids)
	return storyPreview{StoryEditor: editor, Media: media}, err
}

// shotMedia tells which files of the shots can still be shown.
func (s *Server) shotMedia(ctx context.Context, shots []string) (map[string]choiceMedia, error) {
	out := make(map[string]choiceMedia, len(shots))
	ids := slices.DeleteFunc(slices.Clone(shots), func(id string) bool { return !models.IsValidSafeID(id) })
	if len(ids) == 0 {
		return out, nil
	}
	raw, err := json.Marshal(ids)
	if err != nil {
		return out, err
	}
	rows, err := s.opts.Store.Reader().QueryContext(ctx, `
SELECT id, file_path, coalesce(thumb_path,'') FROM topic_shots
WHERE id IN (SELECT value FROM json_each(?))`, string(raw))
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, video, thumb string
		if err := rows.Scan(&id, &video, &thumb); err != nil {
			return out, err
		}
		out[id] = choiceMedia{Video: s.available(video), Thumb: s.available(thumb)}
	}
	return out, rows.Err()
}
