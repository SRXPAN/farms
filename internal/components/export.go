package components

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// The parts of the installer an update of the program itself is made with (internal/update).

// Placed is one file on the disk with its size and SHA-256.
type Placed = placed

// Spare stays free after an installation or an update, so that the database of the farm can always be written.
const Spare = spare

// Fetcher downloads files of a signed list: it goes on from the byte where the line broke and checks every file.
type Fetcher struct{ loader *downloader }

// NewFetcher keeps downloads in dir. pause is the wait before another try, nil is the usual one.
func NewFetcher(dir string, pause func(attempt int) time.Duration) *Fetcher {
	d := newDownloader(dir)
	if pause != nil {
		d.pause = pause
	}
	return &Fetcher{d}
}

// Fetch returns the path of the verified file.
func (f *Fetcher) Fetch(ctx context.Context, file File, progress func(have int64)) (string, error) {
	return f.loader.fetch(ctx, file, progress)
}

// Have is how much of the file is already on the disk.
func (f *Fetcher) Have(file File) int64 { return f.loader.have(file) }

// Unpack writes a whole archive below dst and refuses a name that leads out of it.
func Unpack(archive, dst string) ([]Placed, error) {
	return unpack(archive, dst, func(name string) string { return name })
}

// Hash, WriteAtomic, CopyVerified, Rename and DiskError are the careful file helpers of the installer.
func Hash(name string) (string, error)            { return hashFile(name) }
func WriteAtomic(name string, raw []byte) error   { return writeAtomic(name, raw) }
func CopyVerified(from, to, sha256 string) error  { return copyVerified(from, to, sha256) }
func Rename(from, to string) error                { return rename(from, to) }
func DiskError(err error) error                   { return diskError(err) }
func VersionFile(name string) bool                { return versionFile(name) }
func IsHash(text string) bool                     { return hexSHA.MatchString(text) }
func ReadPack(name string) (p Pack, err error)    { p, _, err = readPack(name); return p, err }
func InstalledPack(root string) (p Pack, e error) { return ReadPack(packState(root)) }

// Changed lists the installed parts whose list entry differs in catalog: they have to be installed again.
func Changed(root string, catalog Catalog) []Component {
	var out []Component
	for _, c := range catalog.Components {
		if mark := InstalledMark(root, c.ID); mark != "" && mark != c.Fingerprint() {
			out = append(out, c)
		}
	}
	return out
}

// InstalledMark is the fingerprint an installed part was made from, "" when it is not installed.
func InstalledMark(root, id string) string {
	var s installed
	raw, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(stateDir), id+".json"))
	if err != nil || json.Unmarshal(raw, &s) != nil {
		return ""
	}
	return s.Fingerprint
}

// Downloads is the folder an installation of parts takes finished downloads from.
func Downloads(root string) string {
	return filepath.Join(root, filepath.FromSlash(stateDir), "downloads")
}

// InstallLock is held while parts are being installed.
func InstallLock(root string) string {
	return filepath.Join(root, filepath.FromSlash(stateDir), "install.lock")
}

// SaveVersion copies the version files of the farm, with the changes of the buyer, into dir.
func SaveVersion(root, dir string) error {
	if err := os.RemoveAll(dir); err != nil {
		return err
	}
	pack, raw, err := readPack(packState(root))
	if errors.Is(err, os.ErrNotExist) {
		return nil // a checkout has no version files of its own
	}
	if err != nil {
		return err
	}
	for _, f := range pack.Files {
		from := filepath.Join(root, filepath.FromSlash(f.Path))
		sum, err := hashFile(from)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err == nil {
			err = copyVerified(from, filepath.Join(dir, filepath.FromSlash(f.Path)), sum)
		}
		if err != nil {
			return err
		}
	}
	return writeAtomic(filepath.Join(dir, PackName), raw) // the last file: without it the copy is not complete
}

// RestoreVersion puts the files of SaveVersion back and removes those only the later version has.
func RestoreVersion(root, dir string) error {
	old, raw, err := readPack(filepath.Join(dir, PackName))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if next, _, err := readPack(packState(root)); err == nil {
		for _, f := range next.Files {
			target := filepath.Join(root, filepath.FromSlash(f.Path))
			if slices.ContainsFunc(old.Files, func(o PackFile) bool { return strings.EqualFold(o.Path, f.Path) }) {
				continue
			}
			if sum, err := hashFile(target); err == nil && sum == f.SHA256 {
				_ = os.Remove(target)
			}
		}
	}
	for _, f := range old.Files {
		from := filepath.Join(dir, filepath.FromSlash(f.Path))
		sum, err := hashFile(from)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err == nil {
			err = copyVerified(from, filepath.Join(root, filepath.FromSlash(f.Path)), sum)
		}
		if err != nil {
			return err
		}
	}
	return writeAtomic(packState(root), raw)
}
