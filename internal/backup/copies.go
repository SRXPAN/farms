package backup

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"farms/internal/config"
)

// The places outside of the farm, named as their connections.
const (
	ToFolder  = "backup:copy"
	ToRestic  = "backup:restic"
	ToCommand = "backup:sync"
)

// Outcome tells what became of the copy in one place.
type Outcome struct {
	Place string
	Err   error
}

// Copies puts a verified snapshot into every place the owner has set. One place that fails does not stop the others.
func Copies(ctx context.Context, cfg config.Config, root, file string) []Outcome {
	var out []Outcome
	if dir := cfg.Value("BACKUP_COPY_DIR"); dir != "" {
		out = append(out, Outcome{ToFolder, copyTo(ctx, dir, root, file, max(1, cfg.BackupKeepCount))})
	}
	if ResticOn(cfg) {
		r, err := NewRestic(cfg, root)
		if err == nil {
			err = r.Backup(ctx, file)
		}
		out = append(out, Outcome{ToRestic, err})
	}
	if ran, err := Sync(ctx, cfg, file); ran || err != nil {
		out = append(out, Outcome{ToCommand, err})
	}
	return out
}

var (
	ErrFolder = errors.New("папка для копій недоступна. Під’єднайте диск або виберіть іншу папку")
	ErrWrite  = errors.New("копію не вдалося записати в папку. Перевірте вільне місце й права на неї")
	ErrBroken = errors.New("записана копія відрізняється від оригіналу. Перевірте диск, на якому лежить папка")
)

// farmFolder keeps the copies of several farms apart: the oldest copies are removed only inside of the own folder.
func farmFolder(dir, root string) string {
	full, err := filepath.Abs(root)
	if err != nil {
		full = root
	}
	host, _ := os.Hostname()
	sum := sha256.Sum256([]byte(strings.ToLower(host + "|" + full)))
	return filepath.Join(dir, "Frankenstein-"+hex.EncodeToString(sum[:4]))
}

// CheckFolder writes and removes a small file, so a wrong folder is found before the first copy.
func CheckFolder(dir, root string) error {
	if st, err := os.Stat(dir); err != nil || !st.IsDir() || !filepath.IsAbs(dir) {
		return ErrFolder
	}
	full, err := filepath.Abs(root)
	if err != nil {
		return ErrFolder
	}
	if rel, err := filepath.Rel(full, dir); err == nil && filepath.IsLocal(rel) {
		return errors.New("ця папка лежить у самій програмі. Виберіть папку на іншому диску або в хмарі")
	}
	f, err := os.CreateTemp(dir, "frankenstein-*.check")
	if err != nil {
		return ErrWrite
	}
	_, err = f.WriteString("ok")
	if err = errors.Join(err, f.Close(), os.Remove(f.Name())); err != nil {
		return ErrWrite
	}
	return nil
}

// SameDrive tells the owner that a broken drive would take both copies.
func SameDrive(a, b string) bool {
	a, _ = filepath.Abs(a)
	b, _ = filepath.Abs(b)
	return filepath.VolumeName(a) != "" && strings.EqualFold(filepath.VolumeName(a), filepath.VolumeName(b))
}

func copyTo(ctx context.Context, dir, root, file string, keep int) error {
	if st, err := os.Stat(dir); err != nil || !st.IsDir() {
		return ErrFolder
	}
	own := farmFolder(dir, root)
	if err := os.MkdirAll(own, 0o700); err != nil {
		return ErrWrite
	}
	want, err := hashOf(ctx, file, nil)
	if err != nil {
		return err
	}
	dest := filepath.Join(own, filepath.Base(file))
	part, err := os.Create(dest + ".part")
	if err != nil {
		return ErrWrite
	}
	defer os.Remove(part.Name())
	_, err = hashOf(ctx, file, part)
	if err = errors.Join(err, part.Sync(), part.Close()); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return ErrWrite
	}
	if got, err := hashOf(ctx, part.Name(), nil); err != nil || got != want {
		return ErrBroken
	}
	if err := os.Rename(part.Name(), dest); err != nil {
		return ErrWrite
	}
	names, err := snapshots(own)
	for err == nil && len(names) > keep {
		_ = os.Remove(filepath.Join(own, names[0]))
		names = names[1:]
	}
	return nil
}

func hashOf(ctx context.Context, file string, also io.Writer) (string, error) {
	f, err := os.Open(file)
	if err != nil {
		return "", err
	}
	defer f.Close()
	sum := sha256.New()
	to := io.Writer(sum)
	if also != nil {
		to = io.MultiWriter(sum, also)
	}
	for err == nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		_, err = io.CopyN(to, f, 8<<20)
	}
	if !errors.Is(err, io.EOF) {
		return "", err
	}
	return hex.EncodeToString(sum.Sum(nil)), nil
}

// snapshots lists the copies of a folder from the oldest to the newest.
func snapshots(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, f := range entries { // ReadDir sorts by name, the name holds the time
		if _, err := time.Parse(pattern, f.Name()); err == nil && f.Type().IsRegular() {
			names = append(names, f.Name())
		}
	}
	return names, nil
}
