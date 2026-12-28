package update

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"farms/internal/components"
)

// saveProgram copies the installed program: the two programs and the files its own list names.
func saveProgram(program, to string) ([]components.Placed, error) {
	pack, err := components.ReadPack(filepath.Join(program, components.PackName))
	if err != nil {
		return nil, fmt.Errorf("%w (%v)", components.ErrPack, err)
	}
	names := []string{ShellExe, CoreExe, components.PackName}
	for _, f := range pack.Files {
		names = append(names, f.Path)
	}
	var out []components.Placed
	for _, name := range names {
		from := filepath.Join(program, filepath.FromSlash(name))
		info, err := os.Stat(from)
		if errors.Is(err, os.ErrNotExist) && name != ShellExe && name != CoreExe {
			continue
		}
		if err != nil {
			return nil, err
		}
		sum, err := components.Hash(from)
		if err == nil {
			err = components.CopyVerified(from, filepath.Join(to, filepath.FromSlash(name)), sum)
		}
		if err != nil {
			return nil, err
		}
		out = append(out, components.Placed{Path: name, Size: info.Size(), SHA256: sum})
	}
	return out, nil
}

const staged = ".new"

// stage writes every file next to its place, checked. A full disk or a read-only folder shows here.
func stage(from, program string, files []components.Placed) error {
	for _, f := range files {
		target := filepath.Join(program, filepath.FromSlash(f.Path))
		if err := components.CopyVerified(filepath.Join(from, filepath.FromSlash(f.Path)), target+staged, f.SHA256); err != nil {
			return err
		}
	}
	return nil
}

func dropStaged(program string, files []components.Placed) {
	for _, f := range files {
		for _, tail := range []string{staged, staged + ".part"} {
			_ = os.Remove(filepath.Join(program, filepath.FromSlash(f.Path)) + tail)
		}
	}
}

// swapIn renames the staged files over the old ones. The programs go last: the lists they read are in place by then.
func swapIn(program string, files []components.Placed) error {
	order := slices.Clone(files)
	slices.SortStableFunc(order, func(a, b components.Placed) int { return rank(a.Path) - rank(b.Path) })
	for _, f := range order {
		target := filepath.Join(program, filepath.FromSlash(f.Path))
		if err := components.Rename(target+staged, target); err != nil {
			return fmt.Errorf("файл %s зайнятий: %w", f.Path, err)
		}
	}
	return nil
}

func rank(name string) int {
	switch name {
	case ShellExe:
		return 2
	case CoreExe:
		return 1
	}
	return 0
}

// dropExtra removes what only the version before had.
func dropExtra(program string, before, now []components.Placed) error {
	for _, f := range before {
		if !slices.ContainsFunc(now, func(n components.Placed) bool { return strings.EqualFold(n.Path, f.Path) }) {
			if err := os.Remove(filepath.Join(program, filepath.FromSlash(f.Path))); err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
		}
	}
	return nil
}

// replaceDB puts a closed copy in place of the database. The journal of SQLite belongs to the old file and goes first.
func replaceDB(from, target string) error {
	fresh := target + staged
	if err := copyFile(from, fresh); err != nil {
		return err
	}
	for _, tail := range []string{"-wal", "-shm"} {
		if err := os.Remove(target + tail); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return components.DiskError(components.Rename(fresh, target))
}

// copyFile copies a large file, puts it on the disk and compares the copy with what was read.
func copyFile(from, to string) error {
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		return components.DiskError(err)
	}
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(to)
	if err != nil {
		return components.DiskError(err)
	}
	h := sha256.New()
	_, err = io.Copy(io.MultiWriter(out, h), in)
	if err = errors.Join(err, out.Sync(), out.Close()); err != nil {
		_ = os.Remove(to)
		return components.DiskError(err)
	}
	if sum, err := components.Hash(to); err != nil || sum != hex.EncodeToString(h.Sum(nil)) {
		return errors.New("копія не збігається з оригіналом, перевірте диск")
	}
	return nil
}

func mark(text string) string {
	sum := sha256.Sum256([]byte(strings.ToLower(filepath.Clean(text))))
	return hex.EncodeToString(sum[:6])
}
