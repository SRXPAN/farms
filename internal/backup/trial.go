package backup

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"farms/internal/config"
)

// Trial is the proof that a copy can bring the farm back.
type Trial struct {
	Place  string `json:"place"`
	At     string `json:"at"` // when the copy was made
	Bytes  int64  `json:"bytes"`
	Brands int64  `json:"brands"`
	Topics int64  `json:"topics"`
	Videos int64  `json:"videos"`
	Posts  int64  `json:"posts"`
	Gone   int64  `json:"gone"` // finished videos whose file is not on this PC: a copy holds the base, not the films
}

// Local is the folder of the farm itself.
const Local = "local"

// Try restores the newest copy of a place into a folder of its own, reads it and removes the folder. The working
// database is neither opened nor changed.
func Try(ctx context.Context, cfg config.Config, root, place string) (Trial, error) {
	t := Trial{Place: place}
	parent := filepath.Join(root, "temp", "restore_check")
	if err := os.MkdirAll(parent, 0o700); err != nil {
		return t, err
	}
	dir, err := os.MkdirTemp(parent, "trial-")
	if err != nil {
		return t, err
	}
	defer os.RemoveAll(dir)
	switch place {
	case ToRestic:
		r, err := NewRestic(cfg, root)
		if err == nil {
			err = r.Restore(ctx, dir)
		}
		if err != nil {
			return t, err
		}
	case Local, ToFolder:
		from := filepath.Join(root, "backups")
		if place == ToFolder {
			if from = cfg.Value("BACKUP_COPY_DIR"); from == "" {
				return t, ErrFolder
			}
			if st, err := os.Stat(from); err != nil || !st.IsDir() {
				return t, ErrFolder
			}
			from = farmFolder(from, root)
		}
		names, err := snapshots(from)
		if err != nil || len(names) == 0 {
			return t, errors.New("тут ще немає жодної копії. Зробіть копію і повторіть")
		}
		name := names[len(names)-1]
		f, err := os.Create(filepath.Join(dir, name))
		if err != nil {
			return t, err
		}
		_, err = hashOf(ctx, filepath.Join(from, name), f)
		if err = errors.Join(err, f.Close()); err != nil {
			return t, errors.New("копію не вдалося прочитати. Перевірте диск, на якому вона лежить")
		}
	default:
		return t, errors.New("для цього місця пробного відновлення немає")
	}
	names, err := snapshots(dir)
	if err != nil || len(names) == 0 {
		return t, errNoSnapshotYet
	}
	file := filepath.Join(dir, names[len(names)-1])
	at, _ := time.Parse(pattern, filepath.Base(file))
	t.At = at.UTC().Format("2006-01-02T15:04:05.000Z")
	if st, err := os.Stat(file); err == nil {
		t.Bytes = st.Size()
	}
	if err := verify(ctx, file); err != nil {
		return t, errors.New("копія пошкоджена, відновитися з неї не вийде. Зробіть нову")
	}
	copyDB, err := sql.Open("sqlite", "file:"+filepath.ToSlash(file)+"?mode=ro&immutable=1")
	if err != nil {
		return t, err
	}
	defer copyDB.Close()
	err = copyDB.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM brands), (SELECT count(*) FROM topics), (SELECT count(*) FROM variants), (SELECT count(*) FROM publications)`).
		Scan(&t.Brands, &t.Topics, &t.Videos, &t.Posts)
	if err != nil {
		return t, errors.New("у копії немає даних ферми")
	}
	var torn int
	if err := copyDB.QueryRowContext(ctx, "SELECT count(*) FROM pragma_foreign_key_check").Scan(&torn); err != nil {
		return t, err
	}
	if torn > 0 {
		return t, fmt.Errorf("копія читається, але в ній розірвано зв’язки між записами: %d. Збережіть її та зробіть нову", torn)
	}
	t.Gone, err = missingFilms(ctx, copyDB, root)
	return t, err
}

func missingFilms(ctx context.Context, copyDB *sql.DB, root string) (int64, error) {
	rows, err := copyDB.QueryContext(ctx, `SELECT video_path FROM variants WHERE coalesce(video_path,'')!='' AND status IN ('REVIEW_BUFFER','READY')`)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	var gone int64
	for rows.Next() {
		var path string
		if err := rows.Scan(&path); err != nil {
			return 0, err
		}
		if !filepath.IsAbs(path) {
			path = filepath.Join(root, path)
		}
		if st, err := os.Stat(path); err != nil || !st.Mode().IsRegular() {
			gone++
		}
	}
	return gone, rows.Err()
}
