package dupes

import (
	"context"
	"os"
	"path/filepath"

	"farms/internal/db"
	"farms/internal/outbox"
)

// CacheDir is where descriptors live. Disk Guard expires old entries like any other cache file.
func CacheDir(root string) string { return filepath.Join(root, "data", "cache", "dupes") }

// Library lists the finished videos and donor files that still exist, and how many are gone. After
// temp/ cleanup a finished video survives only in its Outbox package (like in the gallery).
func Library(ctx context.Context, store *db.Store, root string) (files []File, missing int, err error) {
	media, err := store.ReportMedia(ctx)
	if err != nil {
		return nil, 0, err
	}
	var ids []string
	for _, m := range media {
		if m.Kind == "video" {
			ids = append(ids, m.ID)
		}
	}
	pubs, err := store.ListVariantPackages(ctx, ids)
	if err != nil {
		return nil, 0, err
	}
	packages := map[string]string{}
	for _, p := range pubs {
		if dir, _, _, err := outbox.PackageDir(root, p); err == nil && packages[p.VariantID] == "" {
			packages[p.VariantID] = filepath.Join(dir, "video.mp4")
		}
	}
	for _, m := range media {
		path := m.Path
		if !filepath.IsAbs(path) {
			path = filepath.Join(root, path)
		}
		if !regular(path) && m.Kind == "video" {
			path = packages[m.ID]
		}
		if !regular(path) {
			missing++
			continue
		}
		files = append(files, File{Item: Item{Kind: m.Kind, ID: m.ID, Path: path}, Duration: m.DurationSec})
	}
	return files, missing, nil
}

func regular(path string) bool {
	info, err := os.Stat(path)
	return path != "" && err == nil && info.Mode().IsRegular()
}
