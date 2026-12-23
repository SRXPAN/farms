// Package db manages SQLite writer/reader pools, migrations, daemon locking,
// and atomic CAS state transitions.
package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

// TimeFormat is the fixed-width UTC RFC3339 format used across all SQLite timestamp columns.
const TimeFormat = "2006-01-02T15:04:05.000Z"

// FormatTime formats t as fixed-width UTC RFC3339 for lexicographical SQL comparisons.
func FormatTime(t time.Time) string {
	return t.UTC().Format(TimeFormat)
}

// ParseTime parses a canonical UTC timestamp stored in SQLite.
func ParseTime(s string) (time.Time, error) {
	return time.Parse(TimeFormat, s)
}

// Store owns the single-writer and multi-reader SQLite connection pools.
type Store struct {
	dir    string
	writer *sql.DB
	reader *sql.DB
}

// Open initializes the SQLite database with WAL mode, foreign keys, busy_timeout,
// a single-connection writer pool, and a 4-connection query_only reader pool.
func Open(dbPath string) (*Store, error) {
	absPath, err := filepath.Abs(dbPath)
	if err != nil {
		return nil, fmt.Errorf("абсолютний шлях до БД %s: %w", dbPath, err)
	}
	if err := os.MkdirAll(filepath.Dir(absPath), 0o755); err != nil {
		return nil, fmt.Errorf("створення директорії для БД %s: %w", absPath, err)
	}

	baseDSN := "file:" + filepath.ToSlash(absPath) +
		"?_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)&_pragma=busy_timeout(10000)"

	writer, err := sql.Open("sqlite", baseDSN)
	if err != nil {
		return nil, fmt.Errorf("відкриття writer-пулу SQLite: %w", err)
	}
	writer.SetMaxOpenConns(1)
	writer.SetMaxIdleConns(1)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if err := writer.PingContext(ctx); err != nil {
		_ = writer.Close()
		return nil, fmt.Errorf("пінг writer-пулу SQLite: %w", err)
	}
	if err := verifyPragmas(ctx, writer); err != nil {
		_ = writer.Close()
		return nil, err
	}

	readerDSN := baseDSN + "&_pragma=query_only(1)"
	reader, err := sql.Open("sqlite", readerDSN)
	if err != nil {
		_ = writer.Close()
		return nil, fmt.Errorf("відкриття reader-пулу SQLite: %w", err)
	}
	reader.SetMaxOpenConns(4)
	reader.SetMaxIdleConns(4)

	if err := reader.PingContext(ctx); err != nil {
		_ = reader.Close()
		_ = writer.Close()
		return nil, fmt.Errorf("пінг reader-пулу SQLite: %w", err)
	}

	return &Store{
		dir:    filepath.Dir(absPath),
		writer: writer,
		reader: reader,
	}, nil
}

func verifyPragmas(ctx context.Context, db *sql.DB) error {
	var journal string
	if err := db.QueryRowContext(ctx, "PRAGMA journal_mode;").Scan(&journal); err != nil {
		return fmt.Errorf("перевірка PRAGMA journal_mode: %w", err)
	}
	if !strings.EqualFold(journal, "wal") {
		return fmt.Errorf("очікувався journal_mode=wal, отримано %q", journal)
	}
	var fk int
	if err := db.QueryRowContext(ctx, "PRAGMA foreign_keys;").Scan(&fk); err != nil {
		return fmt.Errorf("перевірка PRAGMA foreign_keys: %w", err)
	}
	if fk != 1 {
		return fmt.Errorf("очікувався foreign_keys=1, отримано %d", fk)
	}
	return nil
}

// Writer exposes the single-connection write handle (never call BeginTx on it; use WithWriteTx).
func (s *Store) Writer() *sql.DB {
	return s.writer
}

// Reader exposes the query_only read pool.
func (s *Store) Reader() *sql.DB {
	return s.reader
}

// Close closes both reader and writer pools.
func (s *Store) Close() error {
	var errs []error
	if s.reader != nil {
		if err := s.reader.Close(); err != nil {
			errs = append(errs, err)
		}
	}
	if s.writer != nil {
		if err := s.writer.Close(); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// WithWriteTx runs fn inside an explicit BEGIN IMMEDIATE transaction on the single writer connection.
func (s *Store) WithWriteTx(ctx context.Context, fn func(conn *sql.Conn) error) error {
	conn, err := s.writer.Conn(ctx)
	if err != nil {
		return fmt.Errorf("отримання writer-з'єднання: %w", err)
	}
	defer conn.Close()

	if _, err := conn.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		return fmt.Errorf("початок BEGIN IMMEDIATE: %w", err)
	}

	committed := false
	defer func() {
		if !committed {
			rbCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_, _ = conn.ExecContext(rbCtx, "ROLLBACK")
		}
	}()

	if err := fn(conn); err != nil {
		return err
	}

	if _, err := conn.ExecContext(ctx, "COMMIT"); err != nil {
		return fmt.Errorf("фіксація транзакції SQLite: %w", err)
	}
	committed = true
	return nil
}

// CheckpointPassive triggers a non-blocking passive WAL checkpoint.
func (s *Store) CheckpointPassive(ctx context.Context) error {
	_, err := s.writer.ExecContext(ctx, "PRAGMA wal_checkpoint(PASSIVE);")
	return err
}
