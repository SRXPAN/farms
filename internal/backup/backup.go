// Package backup creates standalone SQLite snapshots from a live WAL database.
package backup

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"time"

	"farms/internal/db"
)

const pattern = "factory_20060102_150405.db"

func list(root string) ([]string, error) {
	dir := filepath.Join(root, "backups")
	st, err := os.Lstat(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !st.IsDir() || st.Mode()&os.ModeSymlink != 0 {
		return nil, errors.New("backups must be a real directory")
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, f := range entries {
		if _, err := time.Parse(pattern, f.Name()); err == nil && f.Type().IsRegular() {
			names = append(names, f.Name())
		}
	}
	sort.Strings(names)
	return names, nil
}

func Latest(root string) (time.Time, error) {
	names, err := list(root)
	if err != nil || len(names) == 0 {
		return time.Time{}, err
	}
	return time.Parse(pattern, names[len(names)-1])
}

func Create(ctx context.Context, s *db.Store, root string, keep int) (string, error) {
	if keep < 1 {
		return "", errors.New("BACKUP_KEEP_COUNT має бути додатним")
	}
	lock, err := db.AcquireDaemonLock(filepath.Join(root, "data", "backup.lock"))
	if err != nil {
		return "", fmt.Errorf("backup lock: %w", err)
	}
	defer lock.Release()
	dir, err := filepath.Abs(filepath.Join(root, "backups"))
	if err != nil {
		return "", err
	}
	if err = os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	names, err := list(root)
	if err != nil {
		return "", err
	}
	now := time.Now().UTC()
	// Do not overwrite another snapshot taken in the same second.
	for len(names) > 0 && now.Format(pattern) <= names[len(names)-1] {
		latest, _ := time.Parse(pattern, names[len(names)-1])
		if latest.After(now) {
			return "", errors.New("backup timestamp is in the future")
		}
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(time.Second):
			now = time.Now().UTC()
		}
	}
	dest := filepath.Join(dir, now.Format(pattern))
	f, err := os.CreateTemp(dir, "factory-*.part")
	if err != nil {
		return "", err
	}
	part := f.Name()
	defer os.Remove(part)
	if err = f.Close(); err != nil {
		return "", err
	}
	// VACUUM cannot run inside a transaction. Serialize on the existing writer.
	if _, err = s.Writer().ExecContext(ctx, "VACUUM INTO ?", filepath.ToSlash(part)); err != nil {
		return "", err
	}
	if err = verify(ctx, part); err != nil {
		return "", err
	}
	if err = os.Rename(part, dest); err != nil {
		return "", err
	}
	for len(names) >= keep {
		if err = os.Remove(filepath.Join(dir, names[0])); err != nil {
			return dest, err
		}
		names = names[1:]
	}
	return dest, nil
}

func verify(ctx context.Context, path string) error {
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	if err = errors.Join(f.Sync(), f.Close()); err != nil {
		return err
	}
	check, err := sql.Open("sqlite", "file:"+filepath.ToSlash(path)+"?mode=ro&immutable=1")
	if err != nil {
		return err
	}
	defer check.Close()
	var result string
	if err = check.QueryRowContext(ctx, "PRAGMA quick_check").Scan(&result); err != nil {
		return err
	}
	if result != "ok" {
		return fmt.Errorf("backup quick_check: %s", result)
	}
	return nil
}
