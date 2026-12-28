package update

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"farms/internal/backup"
	"farms/internal/components"
	"farms/internal/db"
)

// Migrate brings the database of a farm to this version. A farm that an installer updated has no switch behind it, so
// the copy and the trial are made here: the working database is only changed after the copy has passed.
func Migrate(ctx context.Context, store *db.Store, root string, fsys fs.FS) error {
	applied, pending, err := store.PendingMigrations(ctx, fsys)
	if err != nil {
		return err
	}
	if applied == 0 || pending == 0 || Held(root) { // a new farm, nothing to do or a switch that has done all of this
		return store.MigrateFS(ctx, fsys)
	}
	name, err := backup.Create(ctx, store, root, 1<<20)
	if err != nil {
		return fmt.Errorf("перед оновленням бази не вдалося зробити її копію, базу не змінено: %w", components.DiskError(err))
	}
	if err := tryMigration(ctx, root, name, fsys); err != nil {
		return fmt.Errorf("ця версія не змогла перевести копію вашої бази, саму базу не змінено. Встановіть попередню версію програми, копія лежить у backups\\%s: %w", filepath.Base(name), err)
	}
	return store.MigrateFS(ctx, fsys)
}

func tryMigration(ctx context.Context, root, source string, fsys fs.FS) error {
	dir := at(root, "migration")
	if err := os.RemoveAll(dir); err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	file := filepath.Join(dir, "factory.db")
	if err := copyFile(source, file); err != nil {
		return err
	}
	before, err := ReadFarm(ctx, file)
	if err != nil {
		return err
	}
	trial, err := db.Open(file)
	if err != nil {
		return err
	}
	if err := errors.Join(trial.MigrateFS(ctx, fsys), trial.Close()); err != nil {
		return err
	}
	after, err := ReadFarm(ctx, file)
	if err != nil {
		return err
	}
	return before.Lost(after)
}
