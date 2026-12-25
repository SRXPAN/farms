package pipeline

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"farms/internal/db"
	"farms/internal/models"
)

// PruneShotFiles runs under the produce lock. The DB change has committed, so no
// new clone can acquire an orphaned path. Keep each shared asset independently.
func PruneShotFiles(ctx context.Context, s *db.Store, root string, stale []db.TopicShot) error {
	if len(stale) == 0 {
		return nil
	}
	abs, err := filepath.Abs(root)
	if err != nil {
		return err
	}
	real, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return err
	}
	base := filepath.Join(real, "data", "assets", "topics")
	paths := map[string]string{}
	visit := func(video, thumb string, apply func(string)) {
		for _, p := range []string{video, thumb} {
			if p == "" {
				continue
			}
			p = filepath.FromSlash(strings.ReplaceAll(p, `\`, "/"))
			if !filepath.IsAbs(p) {
				p = filepath.Join(abs, p)
			}
			p = filepath.Clean(p)
			// Compare relative and absolute DB references in one namespace.
			if rel, e := filepath.Rel(abs, p); e == nil && filepath.IsLocal(rel) {
				p = filepath.Join(real, rel)
			}
			apply(p)
			if ext := filepath.Ext(p); strings.EqualFold(ext, ".jpg") {
				stem := strings.TrimSuffix(p, ext)
				apply(stem + ".first.jpg")
				apply(stem + ".last.jpg")
			}
		}
	}
	for _, sh := range stale {
		visit(sh.FilePath, sh.ThumbPath, func(p string) {
			if ownedShotPath(base, p) {
				paths[strings.ToLower(p)] = p
			}
		})
	}
	if len(paths) == 0 {
		return nil
	}
	if err := s.VisitShotPaths(ctx, func(video, thumb string) {
		visit(video, thumb, func(p string) { delete(paths, strings.ToLower(p)) })
	}); err != nil {
		return err
	}
	var problems []error
	for _, p := range paths {
		resolved, err := filepath.EvalSymlinks(p)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil || !strings.EqualFold(resolved, p) || !ownedShotPath(base, resolved) {
			problems = append(problems, errors.New("небезпечне посилання на файл шоту"))
			continue
		}
		info, err := os.Lstat(p)
		if err != nil || !info.Mode().IsRegular() {
			problems = append(problems, errors.New("не вдалося перевірити файл шоту"))
			continue
		}
		if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
			problems = append(problems, err)
		}
	}
	return errors.Join(problems...)
}

// A corrupted path cannot remove other data, folders or unrelated files.
func ownedShotPath(base, p string) bool {
	rel, err := filepath.Rel(base, p)
	if err != nil || !filepath.IsLocal(rel) {
		return false
	}
	part := strings.Split(filepath.ToSlash(rel), "/")
	if (len(part) != 3 && len(part) != 4) || !models.IsValidSafeID(part[0]) || part[1] != "shots" {
		return false
	}
	ext := strings.ToLower(filepath.Ext(p))
	if len(part) == 4 {
		return part[2] == "thumbs" && ext == ".jpg"
	}
	return ext == ".mp4" || ext == ".jpg"
}
