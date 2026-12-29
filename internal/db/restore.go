package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"farms/migrations"
)

var validSQLIdent = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// ErrNewerCopy means the copy was made by a version that knows more than this one.
var ErrNewerCopy = errors.New("цю копію зробила новіша версія програми. Оновіть програму й повторіть")

// RestoreFromSnapshot replaces every row of the database with the rows of a copy, all of them or none. A copy of an
// older version is brought to the present schema aside first, so nothing of later work stays behind. What has already left
// this computer, posts and paid requests, is kept and waits for a person: see Restored.
func (s *Store) RestoreFromSnapshot(ctx context.Context, snapshotPath string) (held Restored, err error) {
	if strings.TrimSpace(snapshotPath) == "" {
		return Restored{}, errors.New("db: порожній шлях бекапу")
	}
	absSnap, err := filepath.Abs(snapshotPath)
	if err != nil {
		return Restored{}, err
	}
	info, err := os.Lstat(absSnap)
	if err != nil || info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() || info.Size() == 0 {
		return Restored{}, errors.New("db: некоректний файл бекапу")
	}
	if err := checkSnapshotIntegrity(ctx, absSnap); err != nil {
		return Restored{}, err
	}
	dir, err := os.MkdirTemp(s.dir, "restore-")
	if err != nil {
		return Restored{}, err
	}
	defer os.RemoveAll(dir)
	fresh := filepath.Join(dir, "factory.db")
	if err := s.presentCopy(ctx, absSnap, fresh); err != nil {
		return Restored{}, err
	}
	conn, err := s.writer.Conn(ctx)
	if err != nil {
		return Restored{}, err
	}
	defer func() { _ = conn.Close() }()
	if _, err := conn.ExecContext(ctx, "PRAGMA foreign_keys = OFF"); err != nil {
		return Restored{}, err
	}
	defer func() { _, _ = conn.ExecContext(context.Background(), "PRAGMA foreign_keys = ON") }()

	if _, err := conn.ExecContext(ctx, "ATTACH DATABASE ? AS restore_src", fresh); err != nil {
		return Restored{}, fmt.Errorf("db: attach snapshot: %w", err)
	}
	defer func() { _, _ = conn.ExecContext(context.Background(), "DETACH DATABASE restore_src") }()

	if _, err := conn.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		return Restored{}, err
	}
	committed := false
	defer func() {
		if !committed {
			_, _ = conn.ExecContext(context.Background(), "ROLLBACK")
		}
	}()
	if held, err = replaceQueue(ctx, conn, time.Now()); err != nil {
		return Restored{}, err
	}
	if _, err := conn.ExecContext(ctx, "COMMIT"); err != nil {
		return Restored{}, err
	}
	committed = true
	return held, nil
}

// presentCopy copies a snapshot and applies the migrations it lacks. The snapshot itself stays as it is.
func (s *Store) presentCopy(ctx context.Context, snapshot, to string) error {
	src, err := sql.Open("sqlite", "file:"+filepath.ToSlash(snapshot)+"?mode=ro&_pragma=busy_timeout(3000)")
	if err != nil {
		return err
	}
	_, err = src.ExecContext(ctx, "VACUUM INTO ?", filepath.ToSlash(to))
	if err = errors.Join(err, src.Close()); err != nil {
		return fmt.Errorf("db: копія бекапу: %w", err)
	}
	fresh, err := Open(to)
	if err != nil {
		return err
	}
	defer fresh.Close()
	var farm int
	if err := fresh.reader.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_master WHERE type='table' AND name='schema_migrations'`).Scan(&farm); err != nil {
		return err
	}
	if farm == 0 {
		return errors.New("db: бекап не містить таблиць робочої БД")
	}
	if err := fresh.MigrateFS(ctx, migrations.FS); err != nil {
		return fmt.Errorf("db: бекап не вдалося привести до цієї версії: %w", err)
	}
	theirs, err := fresh.LatestMigration(ctx)
	if err != nil {
		return err
	}
	ours, err := s.LatestMigration(ctx)
	if err == nil && theirs > ours {
		err = ErrNewerCopy
	}
	return err
}

// replaceRows runs without triggers: they would write rows of their own next to the restored ones.
func replaceRows(ctx context.Context, conn *sql.Conn) error {
	tables, err := commonRestoreTables(ctx, conn)
	if err != nil {
		return err
	}
	triggers, err := dropTriggers(ctx, conn)
	if err != nil {
		return err
	}
	for _, tbl := range tables {
		qName := `"` + tbl.name + `"`
		if _, err := conn.ExecContext(ctx, `DELETE FROM main.`+qName); err != nil {
			return err
		}
		if len(tbl.cols) == 0 { // the copy does not know this table: its rows are later work
			continue
		}
		cols := strings.Join(tbl.cols, ", ")
		stmt := fmt.Sprintf(`INSERT INTO main.%s (%s) SELECT %s FROM restore_src.%s`, qName, cols, cols, qName)
		if _, err := conn.ExecContext(ctx, stmt); err != nil {
			return fmt.Errorf("db: restore table %s: %w", tbl.name, err)
		}
	}
	for _, text := range triggers {
		if _, err := conn.ExecContext(ctx, text); err != nil {
			return fmt.Errorf("db: тригери після відновлення: %w", err)
		}
	}
	return nil
}

func dropTriggers(ctx context.Context, conn *sql.Conn) ([]string, error) {
	rows, err := conn.QueryContext(ctx, `SELECT name, sql FROM main.sqlite_master WHERE type='trigger' ORDER BY rowid`)
	if err != nil {
		return nil, err
	}
	var names, texts []string
	for rows.Next() {
		var name, text string
		if err := rows.Scan(&name, &text); err != nil {
			_ = rows.Close()
			return nil, err
		}
		names, texts = append(names, name), append(texts, text)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return nil, err
	}
	for _, name := range names {
		if !validSQLIdent.MatchString(name) {
			return nil, fmt.Errorf("db: некоректний тригер %q", name)
		}
		if _, err := conn.ExecContext(ctx, `DROP TRIGGER main."`+name+`"`); err != nil {
			return nil, err
		}
	}
	return texts, nil
}

type restoreTable struct {
	name string
	cols []string
}

func checkSnapshotIntegrity(ctx context.Context, path string) error {
	ro, err := sql.Open("sqlite", "file:"+filepath.ToSlash(path)+"?mode=ro&_pragma=busy_timeout(3000)")
	if err != nil {
		return err
	}
	defer func() { _ = ro.Close() }()
	var status string
	if err := ro.QueryRowContext(ctx, "PRAGMA quick_check").Scan(&status); err != nil {
		return fmt.Errorf("db: перевірка цілісності бекапу: %w", err)
	}
	if strings.ToLower(strings.TrimSpace(status)) != "ok" {
		return fmt.Errorf("db: пошкоджений бекап (%s)", status)
	}
	return nil
}

func commonRestoreTables(ctx context.Context, conn *sql.Conn) ([]restoreTable, error) {
	mainList, _, err := listSchemaTables(ctx, conn, "main")
	if err != nil {
		return nil, err
	}
	_, srcSet, err := listSchemaTables(ctx, conn, "restore_src")
	if err != nil {
		return nil, err
	}
	var out []restoreTable
	for _, name := range mainList {
		if !srcSet[name] {
			out = append(out, restoreTable{name: name})
			continue
		}
		cols, err := sharedColumns(ctx, conn, name)
		if err != nil {
			return nil, err
		}
		if len(cols) > 0 {
			out = append(out, restoreTable{name: name, cols: cols})
		}
	}
	return out, nil
}

func listSchemaTables(ctx context.Context, conn *sql.Conn, schema string) ([]string, map[string]bool, error) {
	if schema != "main" && schema != "restore_src" {
		return nil, nil, errors.New("db: invalid schema")
	}
	rows, err := conn.QueryContext(ctx, fmt.Sprintf(`SELECT name FROM %s.sqlite_master WHERE type='table' AND name NOT LIKE 'sqlite_%%' ORDER BY name`, schema))
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = rows.Close() }()
	var list []string
	set := map[string]bool{}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, nil, err
		}
		if !validSQLIdent.MatchString(name) || name == "schema_migrations" {
			continue
		}
		list = append(list, name)
		set[name] = true
	}
	return list, set, rows.Err()
}

func sharedColumns(ctx context.Context, conn *sql.Conn, table string) ([]string, error) {
	if !validSQLIdent.MatchString(table) {
		return nil, fmt.Errorf("db: некоректна таблиця %q", table)
	}
	srcCols, _, err := tableColumns(ctx, conn, "restore_src", table)
	if err != nil {
		return nil, err
	}
	_, mainOrder, err := tableColumns(ctx, conn, "main", table)
	if err != nil {
		return nil, err
	}
	var shared []string
	for _, col := range mainOrder {
		if srcCols[col] {
			shared = append(shared, `"`+col+`"`)
		}
	}
	return shared, nil
}

func tableColumns(ctx context.Context, conn *sql.Conn, schema, table string) (map[string]bool, []string, error) {
	if (schema != "main" && schema != "restore_src") || !validSQLIdent.MatchString(table) {
		return nil, nil, errors.New("db: invalid table query")
	}
	rows, err := conn.QueryContext(ctx, fmt.Sprintf(`PRAGMA %s.table_info("%s")`, schema, table))
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = rows.Close() }()
	set := map[string]bool{}
	var order []string
	for rows.Next() {
		var cid int
		var name, ctype string
		var notnull int
		var dflt sql.NullString
		var pk int
		if err := rows.Scan(&cid, &name, &ctype, &notnull, &dflt, &pk); err != nil {
			return nil, nil, err
		}
		if validSQLIdent.MatchString(name) {
			set[name] = true
			order = append(order, name)
		}
	}
	return set, order, rows.Err()
}

// AskLogins marks the channels whose browser profile is not on this computer: a copy of the database says that somebody
// has signed in, but the sign-in itself never leaves the old computer.
func (s *Store) AskLogins(ctx context.Context, root string) (asked int, err error) {
	err = s.WithWriteTx(ctx, func(conn *sql.Conn) error {
		rows, err := conn.QueryContext(ctx, `SELECT id, profile_dir FROM platform_accounts WHERE publish_mode='camoufox' AND session_status IN ('ACTIVE','VALID')`)
		if err != nil {
			return err
		}
		var gone []string
		for rows.Next() {
			var id, dir string
			if err := rows.Scan(&id, &dir); err != nil {
				_ = rows.Close()
				return err
			}
			if st, err := os.Stat(filepath.Join(root, filepath.FromSlash(dir))); dir == "" || err != nil || !st.IsDir() {
				gone = append(gone, id)
			}
		}
		if err := errors.Join(rows.Err(), rows.Close()); err != nil {
			return err
		}
		for _, id := range gone {
			if _, err := conn.ExecContext(ctx, `UPDATE platform_accounts SET session_status='NEEDS_LOGIN' WHERE id=?`, id); err != nil {
				return err
			}
		}
		asked = len(gone)
		return nil
	})
	return asked, err
}
