package db

import (
	"context"
	"database/sql"
	"fmt"
	"io/fs"
	"os"
	"path"
	"sort"
	"time"
)

// MigrateDir applies all unapplied *.sql migrations from migrationsDir in lexical order.
func (s *Store) MigrateDir(ctx context.Context, migrationsDir string) error {
	return s.MigrateFS(ctx, os.DirFS(migrationsDir))
}

// MigrateFS applies all unapplied *.sql migrations from fsys in lexical order.
func (s *Store) MigrateFS(ctx context.Context, fsys fs.FS) error {
	matches, err := fs.Glob(fsys, "*.sql")
	if err != nil {
		return fmt.Errorf("пошук міграцій: %w", err)
	}
	sort.Strings(matches)

	return s.WithWriteTx(ctx, func(conn *sql.Conn) error {
		const createMeta = `
CREATE TABLE IF NOT EXISTS schema_migrations (
    version    TEXT PRIMARY KEY,
    applied_at TEXT NOT NULL
);`
		if _, err := conn.ExecContext(ctx, createMeta); err != nil {
			return fmt.Errorf("створення schema_migrations: %w", err)
		}

		applied := make(map[string]bool)
		rows, err := conn.QueryContext(ctx, "SELECT version FROM schema_migrations")
		if err != nil {
			return fmt.Errorf("читання schema_migrations: %w", err)
		}
		for rows.Next() {
			var v string
			if err := rows.Scan(&v); err != nil {
				_ = rows.Close()
				return err
			}
			applied[v] = true
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return err
		}
		_ = rows.Close()

		for _, name := range matches {
			version := path.Base(name)
			if applied[version] {
				continue
			}
			sqlBytes, err := fs.ReadFile(fsys, name)
			if err != nil {
				return fmt.Errorf("читання міграції %s: %w", version, err)
			}
			if _, err := conn.ExecContext(ctx, string(sqlBytes)); err != nil {
				return fmt.Errorf("застосування міграції %s: %w", version, err)
			}
			if version == "0009_editorial.sql" {
				if err := backfillFootage(ctx, conn); err != nil {
					return fmt.Errorf("міграція пулу шотів: %w", err)
				}
			}
			if _, err := conn.ExecContext(
				ctx,
				"INSERT INTO schema_migrations(version, applied_at) VALUES(?, ?)",
				version,
				FormatTime(time.Now()),
			); err != nil {
				return fmt.Errorf("фіксація міграції %s: %w", version, err)
			}
		}
		return nil
	})
}

// LatestMigration names the newest applied schema version.
func (s *Store) LatestMigration(ctx context.Context) (string, error) {
	var version string
	err := s.reader.QueryRowContext(ctx, "SELECT coalesce(max(version),'') FROM schema_migrations").Scan(&version)
	return version, err
}

// PendingMigrations counts what the database already has and what fsys would add. It changes nothing.
func (s *Store) PendingMigrations(ctx context.Context, fsys fs.FS) (applied, pending int, err error) {
	names, err := fs.Glob(fsys, "*.sql")
	if err != nil {
		return 0, 0, err
	}
	var known int
	if err := s.reader.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_master WHERE type='table' AND name='schema_migrations'`).Scan(&known); err != nil {
		return 0, 0, err
	}
	if known == 0 {
		return 0, len(names), nil
	}
	if err := s.reader.QueryRowContext(ctx, `SELECT count(*) FROM schema_migrations`).Scan(&applied); err != nil {
		return 0, 0, err
	}
	for _, name := range names {
		var has int
		if err := s.reader.QueryRowContext(ctx, `SELECT count(*) FROM schema_migrations WHERE version=?`, path.Base(name)).Scan(&has); err != nil {
			return 0, 0, err
		}
		pending += 1 - has
	}
	return applied, pending, nil
}
