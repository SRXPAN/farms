package diskguard

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const (
	logArtifactTTL       = 14 * 24 * time.Hour
	logArtifactKeepNew   = 50
	autostartLogMaxBytes = 10 * 1024 * 1024
	autostartLogKeepTail = 1 * 1024 * 1024
	completedCacheTTL    = 14 * 24 * time.Hour
	profilesWarnBytes    = 2 * 1024 * 1024 * 1024
	topicsWarnBytes      = 5 * 1024 * 1024 * 1024
)

func (r *Report) cleanQuotas(ctx context.Context, root string, protected map[string]bool, now time.Time) error {
	for _, sub := range []string{filepath.Join("logs", "devices"), filepath.Join("logs", "publisher")} {
		if err := r.pruneArtifactDir(ctx, filepath.Join(root, sub), logArtifactTTL, logArtifactKeepNew, now); err != nil {
			return err
		}
	}
	if err := r.trimAutostartLog(filepath.Join(root, "logs", "autostart.log")); err != nil {
		return err
	}
	data := filepath.Join(root, "data")
	if info, err := os.Lstat(data); err == nil && !linked(info) {
		if err := r.pruneCompletedCache(ctx, filepath.Join(data, "cache"), protected, now); err != nil {
			return err
		}
		if sz, err := dirBytes(ctx, filepath.Join(data, "profiles")); err == nil && sz > profilesWarnBytes {
			r.Warnings = append(r.Warnings, fmt.Sprintf("data/profiles/ перевищила 2 GiB (%.2f GiB)", float64(sz)/(1<<30)))
		}
		if sz, err := dirBytes(ctx, filepath.Join(data, "assets", "topics")); err == nil && sz > topicsWarnBytes {
			r.Warnings = append(r.Warnings, fmt.Sprintf("data/assets/topics/ перевищила 5 GiB (%.2f GiB)", float64(sz)/(1<<30)))
		}
	}
	return nil
}

func (r *Report) pruneArtifactDir(ctx context.Context, dir string, ttl time.Duration, keepNewest int, now time.Time) error {
	st, err := os.Lstat(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil || !st.IsDir() || linked(st) {
		return nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	type item struct {
		path string
		info fs.FileInfo
	}
	var files []item
	for _, e := range entries {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		ext := strings.ToLower(filepath.Ext(e.Name()))
		if ext != ".png" && ext != ".xml" {
			continue
		}
		info, err := e.Info()
		if err != nil || !info.Mode().IsRegular() || linked(info) {
			continue
		}
		files = append(files, item{path: filepath.Join(dir, e.Name()), info: info})
	}
	sort.Slice(files, func(i, j int) bool { return files[i].info.ModTime().After(files[j].info.ModTime()) })
	for i := keepNewest; i < len(files); i++ {
		if now.Sub(files[i].info.ModTime()) < ttl {
			continue
		}
		if err := r.remove(files[i].path, files[i].info); err != nil {
			return err
		}
	}
	return nil
}

func (r *Report) trimAutostartLog(path string) error {
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) || err != nil || !info.Mode().IsRegular() || linked(info) {
		return nil
	}
	if info.Size() <= autostartLogMaxBytes {
		return nil
	}
	trimmed := info.Size() - autostartLogKeepTail
	if !r.DryRun {
		f, err := os.Open(path)
		if err != nil {
			return err
		}
		buf := make([]byte, autostartLogKeepTail)
		_, rErr := f.ReadAt(buf, info.Size()-autostartLogKeepTail)
		_ = f.Close()
		if rErr != nil {
			return rErr
		}
		if err := os.WriteFile(path, buf, 0o600); err != nil {
			return err
		}
	}
	r.Files++
	r.Bytes += trimmed
	return nil
}

func (r *Report) pruneCompletedCache(ctx context.Context, cacheDir string, protected map[string]bool, now time.Time) error {
	st, err := os.Lstat(cacheDir)
	if errors.Is(err, fs.ErrNotExist) || err != nil || !st.IsDir() || linked(st) {
		return nil
	}
	entries, err := os.ReadDir(cacheDir)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if protected[strings.ToLower(entry.Name())] {
			continue
		}
		full := filepath.Join(cacheDir, entry.Name())
		info, err := entry.Info()
		if err != nil || linked(info) {
			continue
		}
		if !entry.IsDir() {
			if info.Mode().IsRegular() && now.Sub(info.ModTime()) >= completedCacheTTL {
				if err := r.remove(full, info); err != nil {
					return err
				}
			}
			continue
		}
		// Remove expired regular files inside non-protected completed source cache folders.
		if err := filepath.WalkDir(full, func(p string, d fs.DirEntry, wErr error) error {
			if wErr != nil || ctx.Err() != nil {
				return wErr
			}
			di, iErr := d.Info()
			if iErr != nil || linked(di) {
				if d.IsDir() {
					return fs.SkipDir
				}
				return nil
			}
			if di.Mode().IsRegular() && now.Sub(di.ModTime()) >= completedCacheTTL {
				return r.remove(p, di)
			}
			return nil
		}); err != nil {
			return err
		}
		if !r.DryRun {
			_ = os.Remove(full) // succeeds only if empty
		}
	}
	return nil
}

func dirBytes(ctx context.Context, root string) (int64, error) {
	var total int64
	err := filepath.WalkDir(root, func(_ string, d fs.DirEntry, wErr error) error {
		if errors.Is(wErr, fs.ErrNotExist) {
			return nil
		}
		if wErr != nil || ctx.Err() != nil {
			return wErr
		}
		info, err := d.Info()
		if err != nil || linked(info) {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if info.Mode().IsRegular() {
			total += info.Size()
		}
		return nil
	})
	return total, err
}
