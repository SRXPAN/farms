package backup

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base32"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"farms/internal/config"
	"farms/internal/programs"
	"farms/internal/vault"
)

// ResticOn reports whether the farm itself sends copies to restic. A command of the owner that already calls restic keeps
// doing it, two uploads of the same snapshot are of no use.
func ResticOn(cfg config.Config) bool {
	return cfg.Value("RESTIC_REPOSITORY") != "" && cfg.Value("RESTIC_PASSWORD_FILE") != "" &&
		!strings.Contains(strings.ToLower(cfg.Value("BACKUP_SYNC_CMD")), "restic")
}

// Restic runs the program of the owner. The password stays in its file: neither the arguments nor the journal see it.
type Restic struct {
	exe string
	env []string
}

var (
	ErrNoRestic      = errors.New("програму restic не знайдено. Завантажте її та вкажіть файл")
	ErrNoRepository  = errors.New("за цією адресою ще немає сховища restic. Натисніть «Створити сховище»")
	ErrPassword      = errors.New("пароль із файла не підходить до цього сховища")
	ErrNoPassword    = errors.New("файла з паролем restic немає або він порожній")
	ErrLocked        = errors.New("сховище restic зайняте іншою програмою. Повторіть пізніше")
	ErrIncomplete    = errors.New("restic прочитав копію не повністю. Повторіть")
	ErrUnreachable   = errors.New("restic не відкриває сховище. Перевірте адресу, диск або інтернет")
	errNoSnapshotYet = errors.New("у сховищі ще немає жодної копії ферми")
)

// cloudAccess begins the names under which restic and rclone look for the access to a storage in the cloud. The owner sets
// them in Windows, the farm only lets them through.
var cloudAccess = strings.Fields("AWS_ AZURE_ B2_ GOOGLE_ RCLONE_ RESTIC_REST_ ST_ OS_")

// ResticPath finds the program: the file the owner has chosen, the one next to the farm, then PATH.
func ResticPath(cfg config.Config, root string) string {
	if file := cfg.Value("RESTIC_PATH"); file != "" {
		return programs.Resolve(root, "RESTIC_PATH", file)
	}
	if found, _ := filepath.Glob(filepath.Join(root, "tools", "restic", "restic*.exe")); len(found) > 0 {
		full, _ := filepath.Abs(found[len(found)-1])
		return full
	}
	found, _ := exec.LookPath("restic")
	return found
}

func NewRestic(cfg config.Config, root string) (Restic, error) {
	exe := ResticPath(cfg, root)
	if st, err := os.Stat(exe); exe == "" || err != nil || st.IsDir() {
		return Restic{}, ErrNoRestic
	}
	pass := cfg.Value("RESTIC_PASSWORD_FILE")
	if raw, err := os.ReadFile(pass); err != nil || len(bytes.TrimSpace(raw)) == 0 {
		return Restic{}, ErrNoPassword
	}
	env := append(config.AdapterEnv(), "RESTIC_REPOSITORY="+cfg.Value("RESTIC_REPOSITORY"), "RESTIC_PASSWORD_FILE="+pass, "RESTIC_PROGRESS_FPS=0")
	for _, pair := range os.Environ() {
		if slices.ContainsFunc(cloudAccess, func(start string) bool { return strings.HasPrefix(strings.ToUpper(pair), start) }) {
			env = append(env, pair)
		}
	}
	return Restic{exe: exe, env: env}, nil
}

// run never repeats the output of restic: it holds the address of the storage, which may carry a password.
func (r Restic) run(ctx context.Context, limit time.Duration, dir string, args ...string) error {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	cmd := exec.CommandContext(ctx, r.exe, args...)
	cmd.Dir, cmd.Env, cmd.SysProcAttr = dir, r.env, &syscall.SysProcAttr{}
	stop, err := startTree(cmd) // restic may start rclone or ssh
	if err != nil {
		return ErrNoRestic
	}
	defer stop()
	if err = cmd.Wait(); err == nil {
		return nil
	}
	if ctx.Err() != nil {
		return errors.New("restic не встиг закінчити вчасно. Перевірте інтернет і повторіть")
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		switch exit.ExitCode() {
		case 3:
			return ErrIncomplete
		case 10:
			return ErrNoRepository
		case 11:
			return ErrLocked
		case 12:
			return ErrPassword
		}
	}
	return ErrUnreachable
}

const resticTag = "frankenstein"

// Check opens the storage with the password and changes nothing.
func (r Restic) Check(ctx context.Context) error {
	return r.run(ctx, 40*time.Second, "", "cat", "config", "--no-lock", "--quiet")
}

func (r Restic) Init(ctx context.Context) error {
	return r.run(ctx, time.Minute, "", "init", "--quiet")
}

// Backup passes only the name of the file: with the whole path restic would store the rights of its folders as well.
func (r Restic) Backup(ctx context.Context, file string) error {
	full, err := filepath.Abs(file)
	if err != nil {
		return err
	}
	return r.run(ctx, 15*time.Minute, filepath.Dir(full), "backup", "--quiet", "--tag", resticTag, filepath.Base(full))
}

// Restore puts the newest copy into a separate folder.
func (r Restic) Restore(ctx context.Context, to string) error {
	err := r.run(ctx, 15*time.Minute, "", "restore", "latest", "--quiet", "--tag", resticTag, "--target", to)
	if names, _ := snapshots(to); err == nil && len(names) > 0 || errors.Is(err, ErrPassword) || errors.Is(err, ErrNoRepository) || errors.Is(err, ErrLocked) {
		return err
	}
	// Copies made by the former command have no mark.
	return r.run(ctx, 15*time.Minute, "", "restore", "latest", "--quiet", "--include", "factory_*.db", "--target", to)
}

// NewPassword writes a random password into a file only the owner of the PC can read. An existing file is never touched.
func NewPassword(file string) error {
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(file, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	err = vault.Restrict(file) // before the password is inside
	if err == nil {
		raw := make([]byte, 25)
		_, _ = rand.Read(raw)
		_, err = f.WriteString(base32.StdEncoding.EncodeToString(raw))
	}
	if err = errors.Join(err, f.Sync(), f.Close()); err != nil {
		_ = os.Remove(file)
	}
	return err
}
