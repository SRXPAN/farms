package components

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// PackName is the list of version files inside of an installed program. It is written when Setup is built.
const PackName = "package.json"

// ErrPack means the installed program itself is damaged: only its Setup can repair it.
var ErrPack = errors.New("файли програми пошкоджено. Запустіть Setup ще раз, дані залишаться")

// Pack lists the files of one version that the farm reads from its own folder.
type Pack struct {
	Version string     `json:"version"`
	Files   []PackFile `json:"files"`
}

// PackFile is one version file relative to the program and to the farm.
type PackFile struct {
	Path   string `json:"path"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

// The folders a version may write to. Everything else in the data folder belongs to the buyer.
var versionDirs = []string{"config/", "adapters/", "data/assets/fonts/", "licenses/"}

func versionFile(name string) bool {
	if !inside(name) || strings.Contains(name, "/.venv/") {
		return false
	}
	return name == ".env.example" || slices.ContainsFunc(versionDirs, func(d string) bool { return strings.HasPrefix(name, d) })
}

func packState(root string) string {
	return filepath.Join(root, filepath.FromSlash(stateDir), PackName)
}

// Managed tells an installed copy from a checkout, where uv and the developer own the programs.
func Managed(root string) bool {
	_, err := os.Stat(packState(root))
	return err == nil && !checkout(root)
}

func checkout(root string) bool {
	_, err := os.Stat(filepath.Join(root, "go.mod"))
	return err == nil
}

// ListPack describes the version files below dir.
func ListPack(dir, version string) (Pack, error) {
	p := Pack{Version: version}
	err := filepath.WalkDir(dir, func(full string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, err := filepath.Rel(dir, full)
		if err != nil {
			return err
		}
		name := filepath.ToSlash(rel)
		if !versionFile(name) {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		sum, err := hashFile(full)
		if err != nil {
			return err
		}
		p.Files = append(p.Files, PackFile{Path: name, Size: info.Size(), SHA256: sum})
		return nil
	})
	return p, err
}

func readPack(name string) (Pack, []byte, error) {
	var p Pack
	raw, err := os.ReadFile(name)
	if err != nil {
		return p, nil, err
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return p, nil, err
	}
	for _, f := range p.Files {
		if !versionFile(f.Path) {
			return p, nil, fmt.Errorf("недозволений файл версії %q", f.Path)
		}
	}
	return p, raw, nil
}

// Sync brings the version files of the program into the folder of the farm. The data of the buyer is not touched, a
// version file the buyer has changed is kept in backups/version-files. all compares every file, otherwise a farm that
// already has this version only gets back what is missing.
func Sync(program, root string, all bool) error {
	if checkout(root) {
		return nil
	}
	next, raw, err := readPack(filepath.Join(program, PackName))
	if err != nil {
		return fmt.Errorf("%w (%v)", ErrPack, err)
	}
	before, beforeRaw, _ := readPack(packState(root))
	if sameDir(program, root) { // a farm made by version 0.1 lives next to the program, Setup itself has replaced its files
		return writeAtomic(packState(root), raw)
	}
	known := map[string]string{}
	for _, f := range before.Files {
		known[f.Path] = f.SHA256
	}
	same := bytes.Equal(raw, beforeRaw) && !all
	keep := filepath.Join(root, "backups", "version-files", time.Now().Format("20060102-150405"))
	for _, f := range next.Files {
		target := filepath.Join(root, filepath.FromSlash(f.Path))
		_, statErr := os.Stat(target)
		if same && statErr == nil {
			continue
		}
		if statErr == nil {
			sum, err := hashFile(target)
			if err == nil && sum == f.SHA256 {
				continue
			}
			if err == nil && known[f.Path] != "" && sum != known[f.Path] {
				if err := copyVerified(target, filepath.Join(keep, filepath.FromSlash(f.Path)), sum); err != nil {
					return err
				}
			}
		}
		if err := copyVerified(filepath.Join(program, filepath.FromSlash(f.Path)), target, f.SHA256); err != nil {
			return err
		}
	}
	for _, f := range before.Files {
		if slices.ContainsFunc(next.Files, func(n PackFile) bool { return n.Path == f.Path }) {
			continue
		}
		target := filepath.Join(root, filepath.FromSlash(f.Path))
		if sum, err := hashFile(target); err == nil && sum == f.SHA256 {
			_ = os.Remove(target)
		}
	}
	if err := seedSettings(root); err != nil {
		return err
	}
	return writeAtomic(packState(root), raw)
}

// seedSettings gives a new farm its .env once. An existing one is never touched.
func seedSettings(root string) error {
	raw, err := os.ReadFile(filepath.Join(root, ".env.example"))
	if err != nil {
		return nil // a version without the example has nothing to seed
	}
	f, err := os.OpenFile(filepath.Join(root, ".env"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if errors.Is(err, os.ErrExist) {
		return nil
	}
	if err != nil {
		return diskError(err)
	}
	_, err = f.Write(raw)
	return diskError(errors.Join(err, f.Close()))
}

func copyVerified(from, to, sum string) error {
	raw, err := os.ReadFile(from)
	if err != nil {
		return fmt.Errorf("%w (%s)", ErrPack, filepath.Base(from))
	}
	part := to + ".part"
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		return diskError(err)
	}
	if err := os.WriteFile(part, raw, 0o644); err != nil {
		return diskError(err)
	}
	if got, err := hashFile(part); err != nil || got != sum {
		_ = os.Remove(part)
		return fmt.Errorf("%w (%s)", ErrPack, filepath.Base(from))
	}
	return diskError(rename(part, to))
}

func sameDir(a, b string) bool {
	x, errA := os.Stat(a)
	y, errB := os.Stat(b)
	return errA == nil && errB == nil && os.SameFile(x, y)
}
