package diskguard

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"farms/internal/db"
	"farms/internal/models"
)

// Usage counts regular files owned by the farm. Free space on the volume
// is a different measurement. Never follow links, including Windows junctions.
type Usage struct {
	Cache    int64 `json:"cache"`
	Footage  int64 `json:"footage"`
	Profiles int64 `json:"profiles"`
	Backups  int64 `json:"backups"`
	Other    int64 `json:"other"`
}

func Measure(ctx context.Context, root string) (Usage, error) {
	var u Usage
	for _, name := range []string{"data", "temp", "outbox", "logs", "backups"} {
		dir := filepath.Join(root, name)
		err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			if err != nil {
				return err
			}
			info, err := d.Info()
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			if err != nil {
				return err
			}
			if linked(info) {
				if d.IsDir() {
					return fs.SkipDir
				}
				return nil
			}
			if !info.Mode().IsRegular() {
				return nil
			}
			rel, err := filepath.Rel(dir, path)
			if err != nil {
				return err
			}
			rel = strings.ToLower(filepath.ToSlash(rel))
			switch {
			case name == "backups":
				u.Backups += info.Size()
			case name == "data" && strings.HasPrefix(rel, "cache/"):
				u.Cache += info.Size()
			case name == "data" && strings.HasPrefix(rel, "assets/topics/"):
				u.Footage += info.Size()
			case name == "data" && strings.HasPrefix(rel, "profiles/"):
				u.Profiles += info.Size()
			default:
				u.Other += info.Size()
			}
			return nil
		})
		if err != nil {
			return Usage{}, err
		}
	}
	return u, nil
}

// Matches llm.CacheKey, including its 24 hexadecimal suffix characters.
var cachedLLM = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,39}_[0-9a-f]{24}\.json$`)

// ClearCache is narrower than periodic cleanup. Only regenerable JSON entries
// of finished work can be removed. Neither a video nor a .part is a cache entry.
func ClearCache(ctx context.Context, store *db.Store, root, lockPath string) (Report, error) {
	var report Report
	data := filepath.Join(root, "data")
	st, err := os.Lstat(data)
	if err != nil {
		return report, err
	}
	if linked(st) || !st.IsDir() {
		return report, errors.New("очищення можливе лише в локальній папці data")
	}
	for _, path := range []string{lockPath, db.StageLockPath(lockPath, db.StageCollect), db.StageLockPath(lockPath, db.StageProduce)} {
		lock, err := db.AcquireDaemonLock(path)
		if err != nil {
			return report, err
		}
		defer lock.Release()
	}
	protected, err := protectedSources(ctx, store)
	if err != nil {
		return report, err
	}
	cache := filepath.Join(data, "cache")
	err = filepath.WalkDir(cache, func(path string, d fs.DirEntry, err error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if linked(info) {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if path == cache {
			return nil
		}
		rel, err := filepath.Rel(cache, path)
		if err != nil {
			return err
		}
		parts := strings.Split(filepath.ToSlash(rel), "/")
		if !models.IsValidSafeID(parts[0]) || protected[strings.ToLower(parts[0])] {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		transcript := len(parts) == 2 && parts[1] == "transcript.json"
		llm := len(parts) == 3 && parts[1] == "llm" && cachedLLM.MatchString(parts[2])
		if info.Mode().IsRegular() && (transcript || llm) {
			return report.remove(path, info)
		}
		return nil
	})
	return report, err
}
