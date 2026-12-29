package backup

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"farms/internal/config"
	"farms/internal/db"
	"farms/migrations"
)

func farmWithCopy(t *testing.T) (string, string) {
	t.Helper()
	root := t.TempDir()
	s, err := db.Open(filepath.Join(root, "data", "factory.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := context.Background()
	if err := s.MigrateFS(ctx, migrations.FS); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Writer().Exec(`INSERT INTO brands(id,name,slug,niche,language,market_country,target_timezone,created_at,updated_at) VALUES('b1','Б','b','n','uk-UA','UA','UTC','x','x')`); err != nil {
		t.Fatal(err)
	}
	file, err := Create(ctx, s, root, 5)
	if err != nil {
		t.Fatal(err)
	}
	return root, file
}

func with(pairs ...string) config.Config {
	c := config.Config{BackupKeepCount: 2, Extras: map[string]string{}}
	for i := 0; i < len(pairs); i += 2 {
		c.Extras[pairs[i]] = pairs[i+1]
	}
	return c
}

// The copy is compared with the original, old ones leave only the own folder and nothing foreign is removed.
func TestFolderCopy(t *testing.T) {
	ctx := context.Background()
	root, file := farmWithCopy(t)
	shelf := t.TempDir()
	foreign := filepath.Join(shelf, "factory_20200101_000000.db")
	if err := os.WriteFile(foreign, []byte("іншої ферми"), 0o600); err != nil {
		t.Fatal(err)
	}
	own := farmFolder(shelf, root)
	if err := os.MkdirAll(own, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"factory_20200101_000000.db", "factory_20200102_000000.db"} {
		if err := os.WriteFile(filepath.Join(own, name), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	cfg := with("BACKUP_COPY_DIR", shelf)
	if out := Copies(ctx, cfg, root, file); len(out) != 1 || out[0].Place != ToFolder || out[0].Err != nil {
		t.Fatal(out)
	}
	names, _ := snapshots(own)
	if len(names) != 2 || names[1] != filepath.Base(file) {
		t.Fatal(names)
	}
	if _, err := os.Stat(foreign); err != nil {
		t.Fatal("видалено чужий файл")
	}
	before, _ := os.ReadFile(filepath.Join(root, "data", "factory.db"))
	got, err := Try(ctx, cfg, root, ToFolder)
	if err != nil || got.Brands != 1 || got.Bytes == 0 || got.At == "" {
		t.Fatal(got, err)
	}
	after, _ := os.ReadFile(filepath.Join(root, "data", "factory.db"))
	if left, _ := os.ReadDir(filepath.Join(root, "temp", "restore_check")); len(left) != 0 || string(before) != string(after) {
		t.Fatal("пробне відновлення лишило слід", left)
	}
	if err := os.WriteFile(filepath.Join(own, names[1]), []byte("зіпсовано"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Try(ctx, cfg, root, ToFolder); err == nil || !strings.Contains(err.Error(), "пошкоджена") {
		t.Fatal(err)
	}
	// An unplugged drive must not create a folder on the wrong one.
	gone := filepath.Join(shelf, "немає")
	if out := Copies(ctx, with("BACKUP_COPY_DIR", gone), root, file); !errors.Is(out[0].Err, ErrFolder) {
		t.Fatal(out)
	}
	if _, err := os.Stat(gone); err == nil {
		t.Fatal("папку створено")
	}
	if CheckFolder(filepath.Join(root, "backups"), root) == nil || CheckFolder(gone, root) == nil || CheckFolder(shelf, root) != nil {
		t.Fatal("перевірка папки")
	}
}

// A place that fails does not take the others with it, and a command that calls restic is not doubled.
func TestCopiesAreIndependent(t *testing.T) {
	root, file := farmWithCopy(t)
	cfg := with("RESTIC_REPOSITORY", "rest:https://user:secret-in-address@host/", "RESTIC_PASSWORD_FILE", filepath.Join(root, "none"),
		"RESTIC_PATH", filepath.Join(root, "none.exe"), "BACKUP_COPY_DIR", t.TempDir())
	out := Copies(context.Background(), cfg, root, file)
	if len(out) != 2 || out[0].Err != nil || !errors.Is(out[1].Err, ErrNoRestic) || strings.Contains(out[1].Err.Error(), "secret-in-address") {
		t.Fatal(out)
	}
	cfg.Extras["BACKUP_SYNC_CMD"] = "powershell -File scripts/backup_restic.ps1"
	if ResticOn(cfg) {
		t.Fatal("копія пішла б у сховище двічі")
	}
}

// The real program: the storage does not exist, is created, takes a copy, gives it back and refuses a wrong password.
func TestRealRestic(t *testing.T) {
	found, _ := filepath.Glob(filepath.Join("..", "..", "tools", "restic", "restic*.exe"))
	if len(found) == 0 {
		t.Skip("restic is not installed in tools/restic")
	}
	exe, _ := filepath.Abs(found[0])
	ctx := context.Background()
	root, file := farmWithCopy(t)
	pass := filepath.Join(t.TempDir(), "keys", "password.txt")
	if err := NewPassword(pass); err != nil {
		t.Fatal(err)
	}
	if raw, _ := os.ReadFile(pass); len(raw) != 40 {
		t.Fatal("короткий пароль", len(raw))
	}
	if err := NewPassword(pass); !errors.Is(err, os.ErrExist) {
		t.Fatal("пароль перезаписано", err)
	}
	if raw, err := exec.Command("icacls", pass).CombinedOutput(); err == nil && strings.Contains(string(raw), "Users:") {
		t.Fatal("файл із паролем бачать інші", string(raw))
	}
	cfg := with("RESTIC_REPOSITORY", filepath.Join(t.TempDir(), "сховище"), "RESTIC_PASSWORD_FILE", pass, "RESTIC_PATH", exe)
	r, err := NewRestic(cfg, root)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Check(ctx); !errors.Is(err, ErrNoRepository) {
		t.Fatal(err)
	}
	if err := errors.Join(r.Init(ctx), r.Check(ctx)); err != nil {
		t.Fatal(err)
	}
	if _, err := Try(ctx, cfg, root, ToRestic); err == nil {
		t.Fatal("порожнє сховище відновилося")
	}
	if out := Copies(ctx, cfg, root, file); len(out) != 1 || out[0].Err != nil {
		t.Fatal(out)
	}
	if got, err := Try(ctx, cfg, root, ToRestic); err != nil || got.Brands != 1 {
		t.Fatal(got, err)
	}
	wrong := filepath.Join(t.TempDir(), "wrong.txt")
	if err := os.WriteFile(wrong, []byte("not-it"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg.Extras["RESTIC_PASSWORD_FILE"] = wrong
	if r, err = NewRestic(cfg, root); err != nil {
		t.Fatal(err)
	}
	if err := r.Check(ctx); !errors.Is(err, ErrPassword) {
		t.Fatal(err)
	}
}

// A copy that opens may still be of no use: the trial finds records that point nowhere and says which films are gone.
func TestTrialLooksAtLinksAndFilms(t *testing.T) {
	ctx := context.Background()
	root, _ := farmWithCopy(t)
	film := filepath.Join(root, "temp", "film.mp4")
	_ = os.MkdirAll(filepath.Dir(film), 0o700)
	if err := os.WriteFile(film, []byte("film"), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := db.Open(filepath.Join(root, "data", "factory.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	run := func(q string, args ...any) {
		t.Helper()
		if _, err := s.Writer().Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	again := func() (Trial, error) {
		t.Helper()
		_ = os.RemoveAll(filepath.Join(root, "backups")) // names go by the second
		if _, err := Create(ctx, s, root, 5); err != nil {
			t.Fatal(err)
		}
		return Try(ctx, with(), root, Local)
	}
	run(`INSERT INTO sources(id,url,origin_platform,external_id,created_at,updated_at) VALUES('s1','u','youtube','k','x','x')`)
	for n, path := range []string{film, filepath.Join(root, "temp", "gone.mp4"), ""} {
		id := string(rune('a' + n))
		run(`INSERT INTO source_clips(id,source_id,start_ms,end_ms,recipe_id,created_at,updated_at) VALUES(?,'s1',?,?,'r','x','x')`, id, n*1000, n*1000+900)
		run(`INSERT INTO variants(id,clip_id,brand_id,recipe_id,language,status,video_path,created_at,updated_at) VALUES(?,?,'b1','r','uk-UA','READY',?,'x','x')`, id, id, path)
	}
	if got, err := again(); err != nil || got.Videos != 3 || got.Gone != 1 {
		t.Fatal(got, err)
	}
	run("PRAGMA foreign_keys=OFF")
	run("DELETE FROM source_clips WHERE id='a'")
	if _, err := again(); err == nil || !strings.Contains(err.Error(), "розірвано") {
		t.Fatal(err)
	}
}
