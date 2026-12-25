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
)

var validSQLIdent = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// RestoreFromSnapshot verifies integrity on snapshotPath and atomically replaces all
// user table rows inside main while leaving WAL connections open and schema intact.
func (s *Store) RestoreFromSnapshot(ctx context.Context, snapshotPath string) error {
	if strings.TrimSpace(snapshotPath) == "" {
		return errors.New("db: порожній шлях бекапу")
	}
	absSnap, err := filepath.Abs(snapshotPath)
	if err != nil {
		return err
	}
	info, err := os.Lstat(absSnap)
	if err != nil || info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() || info.Size() == 0 {
		return errors.New("db: некоректний файл бекапу")
	}
	if err := checkSnapshotIntegrity(ctx, absSnap); err != nil {
		return err
	}
	conn, err := s.writer.Conn(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close() }()
	if _, err := conn.ExecContext(ctx, "PRAGMA foreign_keys = OFF"); err != nil {
		return err
	}
	defer func() { _, _ = conn.ExecContext(context.Background(), "PRAGMA foreign_keys = ON") }()

	if _, err := conn.ExecContext(ctx, "ATTACH DATABASE ? AS restore_src", absSnap); err != nil {
		return fmt.Errorf("db: attach snapshot: %w", err)
	}
	defer func() { _, _ = conn.ExecContext(context.Background(), "DETACH DATABASE restore_src") }()

	tables, err := commonRestoreTables(ctx, conn)
	if err != nil {
		return err
	}
	if len(tables) == 0 {
		return errors.New("db: бекап не містить таблиць робочої БД")
	}
	if _, err := conn.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		return err
	}
	committed := false
	defer func() {
		if !committed {
			_, _ = conn.ExecContext(context.Background(), "ROLLBACK")
		}
	}()
	for _, tbl := range tables {
		qName := `"` + tbl.name + `"`
		if _, err := conn.ExecContext(ctx, `DELETE FROM main.`+qName); err != nil {
			return err
		}
		cols := strings.Join(tbl.cols, ", ")
		stmt := fmt.Sprintf(`INSERT INTO main.%s (%s) SELECT %s FROM restore_src.%s`, qName, cols, cols, qName)
		if _, err := conn.ExecContext(ctx, stmt); err != nil {
			return fmt.Errorf("db: restore table %s: %w", tbl.name, err)
		}
	}
	if _, err := conn.ExecContext(ctx, "COMMIT"); err != nil {
		return err
	}
	committed = true
	return nil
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
