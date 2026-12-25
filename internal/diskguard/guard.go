// Package diskguard enforces free space and removes expired factory artifacts.
package diskguard

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"farms/internal/config"
	"farms/internal/db"
	"farms/internal/outbox"
)

type Report struct {
	Files    int
	Bytes    int64
	Packages int
	DryRun   bool
	FreeGB   float64
	Blocked  bool
	Warnings []string
}

func (r Report) String() string {
	return fmt.Sprintf("Файлів %d, пакетів %d, %.1f MiB, вільно %.1f GiB", r.Files, r.Packages, float64(r.Bytes)/(1<<20), r.FreeGB)
}

// Cleanup is exclusive with every pipeline pass, including topic rendering.
func Cleanup(ctx context.Context, s *db.Store, root, lockPath string, c config.Config, dry bool) (Report, error) {
	lock, err := db.AcquireDaemonLock(lockPath)
	if err != nil {
		return Report{}, err
	}
	defer lock.Release()
	return clean(ctx, s, root, c, dry)
}

// EnsureLocked must run inside factory.lock before any heavy job starts.
func EnsureLocked(ctx context.Context, s *db.Store, root string, c config.Config) error {
	free, err := FreeBytes(root)
	if err != nil {
		return err
	}
	if float64(free)/(1<<30) >= float64(minGB(c)) {
		return nil
	}
	r, err := clean(ctx, s, root, c, false)
	if err != nil {
		return fmt.Errorf("Disk Guard: %w", err)
	}
	if r.Blocked {
		return fmt.Errorf("Disk Guard: старт заблоковано, вільно %.2f GiB, потрібно %d GiB", r.FreeGB, minGB(c))
	}
	return nil
}

func minGB(c config.Config) int {
	if c.DiskMinFreeGB <= 0 {
		return 15
	}
	return c.DiskMinFreeGB
}

func clean(ctx context.Context, s *db.Store, root string, c config.Config, dry bool) (Report, error) {
	r := Report{DryRun: dry}
	days := c.OutboxRetentionDays
	if days == 0 {
		days = 7
	}
	if days < 1 || days > 36500 {
		return r, errors.New("OUTBOX_RETENTION_DAYS має бути 1..36500")
	}
	now := time.Now().UTC()
	protected, err := protectedSources(ctx, s)
	if err != nil {
		return r, err
	}
	pubs, err := publishedPackages(ctx, s)
	if err != nil {
		return r, err
	}
	if err = r.expired(ctx, filepath.Join(root, "temp"), protected, now, false); err != nil {
		return r, err
	}
	data := filepath.Join(root, "data")
	if info, e := os.Lstat(data); e == nil && !linked(info) {
		if err = r.expired(ctx, filepath.Join(data, "cache"), protected, now, true); err != nil {
			return r, err
		}
	}
	if err = r.cleanQuotas(ctx, root, protected, now); err != nil {
		return r, err
	}
	for _, p := range pubs {
		if ctx.Err() != nil {
			return r, ctx.Err()
		}
		if p.PublishedAt == nil {
			continue
		}
		t, err := db.ParseTime(*p.PublishedAt)
		if err != nil || !t.Before(now.AddDate(0, 0, -days)) {
			continue
		}
		if _, err = db.ParseTime(p.ScheduledAt); err != nil {
			continue
		}
		dir, _, _, err := outbox.PackageDir(root, p)
		if err != nil {
			return r, err
		}
		if err = r.removePackage(root, dir); err != nil {
			return r, err
		}
	}
	free, err := FreeBytes(root)
	r.FreeGB = float64(free) / (1 << 30)
	r.Blocked = r.FreeGB < float64(minGB(c))
	return r, err
}

// Cleanup can run before the first UI upgrade. Read only the path and expiry
// fields, without migrating a user's database during a dry run.
func publishedPackages(ctx context.Context, s *db.Store) ([]db.PublicationDetail, error) {
	var hasMode bool
	if err := s.Reader().QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM pragma_table_info('platform_accounts') WHERE name='publish_mode')`).Scan(&hasMode); err != nil {
		return nil, err
	}
	q := `SELECT p.id,p.account_id,p.scheduled_at,p.published_at,b.target_timezone
 FROM publications p JOIN variants v ON v.id=p.variant_id
 JOIN brands b ON b.id=v.brand_id JOIN platform_accounts a ON a.id=p.account_id
 WHERE p.status='PUBLISHED' AND a.execution_mode='manual_outbox'`
	if hasMode {
		q += " AND a.publish_mode='manual_outbox'"
	}
	rows, err := s.Reader().QueryContext(ctx, q)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var pubs []db.PublicationDetail
	for rows.Next() {
		var p db.PublicationDetail
		if err = rows.Scan(&p.ID, &p.AccountID, &p.ScheduledAt, &p.PublishedAt, &p.TargetTimezone); err != nil {
			return nil, err
		}
		pubs = append(pubs, p)
	}
	return pubs, rows.Err()
}

func (r *Report) expired(ctx context.Context, temp string, protected map[string]bool, now time.Time, partsOnly bool) error {
	return filepath.WalkDir(temp, func(path string, d fs.DirEntry, err error) error {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		if ctx.Err() != nil {
			return ctx.Err()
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
		if path == temp {
			return nil
		}
		if protected[strings.ToLower(d.Name())] {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if !info.Mode().IsRegular() {
			return nil
		}
		ttl := 7 * 24 * time.Hour
		if strings.HasSuffix(d.Name(), ".part") || strings.Contains(d.Name(), ".part.") {
			ttl = 24 * time.Hour
		} else if partsOnly {
			return nil
		}
		if now.Sub(info.ModTime()) < ttl {
			return nil
		}
		return r.remove(path, info)
	})
}

func (r *Report) remove(path string, info fs.FileInfo) error {
	if !r.DryRun {
		if err := os.Remove(path); err != nil {
			return err
		}
	}
	r.Files++
	r.Bytes += info.Size()
	return nil
}

// Never follow junctions or remove user-added files in a published package.
func (r *Report) removePackage(root, dir string) error {
	rel, err := filepath.Rel(root, dir)
	if err != nil || !filepath.IsLocal(rel) {
		return errors.New("unsafe outbox path")
	}
	path := root
	for _, part := range strings.Split(rel, string(filepath.Separator)) {
		path = filepath.Join(path, part)
		st, err := os.Lstat(path)
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		if !st.IsDir() || linked(st) {
			return nil
		}
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	var files []fs.FileInfo
	for _, entry := range entries {
		switch entry.Name() {
		case "video.mp4", "cover.jpg", "meta.json", "caption.txt", "subs.srt", "subs.vtt", "passport.json":
		default:
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() || linked(info) {
			return nil
		}
		files = append(files, info)
	}
	for _, info := range files {
		if err = r.remove(filepath.Join(dir, info.Name()), info); err != nil {
			return err
		}
	}
	r.Packages++
	if !r.DryRun {
		return os.Remove(dir)
	}
	return nil
}

// Preserve retryable and in-flight work, including all sibling files of a source.
func protectedSources(ctx context.Context, s *db.Store) (map[string]bool, error) {
	rows, err := s.Reader().QueryContext(ctx, `
 SELECT id FROM sources WHERE status NOT IN ('CLIPPED','FAILED','QUARANTINE') OR worker_boot_id IS NOT NULL
 UNION SELECT id FROM topics WHERE status='SCOUTING'
 UNION SELECT source_id FROM source_clips WHERE status IN ('PENDING','CUTTING') OR worker_boot_id IS NOT NULL
 UNION SELECT c.source_id FROM variants v JOIN source_clips c ON c.id=v.clip_id
 WHERE v.worker_boot_id IS NOT NULL OR (v.status NOT IN ('FAILED','QUARANTINE') AND (
 v.status!='READY' OR NOT EXISTS(SELECT 1 FROM publications p WHERE p.variant_id=v.id AND p.status='PUBLISHED')
 OR EXISTS(SELECT 1 FROM publications p WHERE p.variant_id=v.id AND p.status NOT IN ('PUBLISHED','SUPERSEDED','CANCELLED'))))
 UNION SELECT s.id FROM sources s WHERE s.status='CLIPPED' AND NOT EXISTS
 (SELECT 1 FROM source_clips c JOIN variants v ON v.clip_id=c.id WHERE c.source_id=s.id)`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	keep := map[string]bool{}
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			return nil, err
		}
		keep[strings.ToLower(id)] = true
	}
	return keep, rows.Err()
}
