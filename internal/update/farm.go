package update

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
)

// Farm is what must survive a switch: the identifiers of everything a person made and the queue itself.
type Farm struct {
	Migration string
	Loose     bool                         // a record points at one that is not there
	Rows      map[string]map[string]string // table -> id -> the values that may not change
}

// What is compared. The queue and the links of a channel are compared by value, the rest by presence.
var kept = []struct{ table, title, query string }{
	{"brands", "бренди", `SELECT id, status FROM brands`},
	{"platform_accounts", "канали", `SELECT id, brand_id || '|' || platform || '|' || handle || '|' || execution_mode || '|' || profile_dir || '|' || coalesce(proxy_id,'') || '|' || account_status FROM platform_accounts`},
	{"sources", "джерела", `SELECT id, '' FROM sources`},
	{"topics", "теми", `SELECT id, brand_id FROM topics`},
	{"variants", "відео", `SELECT id, brand_id || '|' || status FROM variants`},
	{"publications", "публікації", `SELECT id, account_id || '|' || status || '|' || coalesce(scheduled_at,'') FROM publications`},
}

var errUnread = errors.New("базу даних не вдалося прочитати")

// ReadFarm reads a database without changing it. It may be in use.
func ReadFarm(ctx context.Context, file string) (Farm, error) {
	f := Farm{Rows: map[string]map[string]string{}}
	c, err := sql.Open("sqlite", "file:"+filepath.ToSlash(file)+"?_pragma=busy_timeout(10000)&_pragma=query_only(1)")
	if err != nil {
		return f, err
	}
	defer c.Close()
	var state string
	if err := c.QueryRowContext(ctx, `PRAGMA quick_check`).Scan(&state); err != nil || state != "ok" {
		return f, fmt.Errorf("%w: файл пошкоджено", errUnread)
	}
	if err := c.QueryRowContext(ctx, `SELECT coalesce(max(version),'') FROM schema_migrations`).Scan(&f.Migration); err != nil {
		return f, fmt.Errorf("%w: це не база Frankenstein", errUnread)
	}
	broken, err := c.QueryContext(ctx, `PRAGMA foreign_key_check`)
	if err != nil {
		return f, err
	}
	f.Loose = broken.Next()
	if err := errors.Join(broken.Err(), broken.Close()); err != nil {
		return f, err
	}
	for _, k := range kept {
		rows, err := c.QueryContext(ctx, k.query)
		if err != nil {
			return f, fmt.Errorf("%w: %s", errUnread, k.title)
		}
		list := map[string]string{}
		for rows.Next() {
			var id, value string
			if err := rows.Scan(&id, &value); err != nil {
				_ = rows.Close()
				return f, err
			}
			list[id] = value
		}
		if err := errors.Join(rows.Err(), rows.Close()); err != nil {
			return f, err
		}
		f.Rows[k.table] = list
	}
	return f, nil
}

// Lost names what is missing or different in after, nil when everything is in place.
func (f Farm) Lost(after Farm) error {
	for _, k := range kept {
		gone, changed := 0, 0
		for id, value := range f.Rows[k.table] {
			switch now, ok := after.Rows[k.table][id]; {
			case !ok:
				gone++
			case now != value:
				changed++
			}
		}
		if gone+changed > 0 {
			return fmt.Errorf("після оновлення бази не збігаються %s: зникло %d, змінилося %d", k.title, gone, changed)
		}
	}
	if after.Loose && !f.Loose {
		return errors.New("після оновлення бази порушено зв’язки між записами")
	}
	return nil
}
