// Package update replaces an installed version of the program with a signed ready one: it downloads the kit, tries it on
// a copy of the farm, switches the program and the database together and returns both when the new version does not work.
package update

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"farms/internal/components"
)

// Names of the published files. They lie next to each other at the address of the updates.
const (
	ReleaseName   = "release.json"
	SignatureName = "release.json.sig"
	KitName       = "kit.zip" // the name of the kit inside of an update file
	SchemaVersion = 1
	Platform      = "windows-x64"
	ShellExe      = "Frankenstein.exe"
	CoreExe       = "factory.exe"
)

// Reasons a person can act on.
var (
	ErrUntrusted = errors.New("підпис оновлення недійсний. Нічого не змінено, візьміть файл з офіційного джерела")
	ErrDamaged   = errors.New("файл оновлення пошкоджено. Нічого не змінено, завантажте його ще раз")
	ErrNewest    = errors.New("у вас уже остання версія")
)

// Release describes one ready version. The owner signs it, so everything below can be relied on.
type Release struct {
	SchemaVersion int      `json:"schema_version"`
	Version       string   `json:"version"`
	Platform      string   `json:"platform"`
	Released      string   `json:"released"`
	Changes       []string `json:"changes"`
	From          string   `json:"from"`     // the oldest version that updates to this one directly
	Database      string   `json:"database"` // the newest migration its core knows
	Kit           Kit      `json:"kit"`
	Parts         []Part   `json:"parts"`
}

// Kit is the archive with the program.
type Kit struct {
	Name     string `json:"name"`
	Size     int64  `json:"size"`
	SHA256   string `json:"sha256"`
	Unpacked int64  `json:"unpacked"`
}

// Part is a program, a voice or a Python environment the version was tested with.
type Part struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	Version     string `json:"version"`
	License     string `json:"license"`
	Fingerprint string `json:"fingerprint"`
	Download    int64  `json:"download"`
	Unpacked    int64  `json:"unpacked"`
}

var (
	versionForm   = regexp.MustCompile(`^(\d{1,4})\.(\d{1,4})\.(\d{1,4})$`)
	kitForm       = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,99}\.zip$`)
	migrationForm = regexp.MustCompile(`^\d{4}_[a-z0-9_]+\.sql$`)
)

// openKey is the open half of the key of the owner. A test puts its own in place.
var openKey = components.PublicKey

// Open checks the signature first and reads the text only then.
func Open(raw, sig []byte) (Release, error) {
	if !components.VerifySignature(raw, sig, openKey()) {
		return Release{}, ErrUntrusted
	}
	return ParseRelease(raw)
}

// ParseRelease reads a description and checks everything the update relies on.
func ParseRelease(raw []byte) (Release, error) {
	var r Release
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&r); err != nil {
		return r, fmt.Errorf("опис оновлення не читається: %w", err)
	}
	switch {
	case r.SchemaVersion != SchemaVersion:
		return r, errors.New("це оновлення для новішої програми. Завантажте повний інсталятор")
	case r.Platform != Platform:
		return r, errors.New("це оновлення не для Windows x64")
	case !versionForm.MatchString(r.Version) || !versionForm.MatchString(r.From) || Compare(r.From, r.Version) >= 0:
		return r, errors.New("опис оновлення: некоректні версії")
	case !migrationForm.MatchString(r.Database):
		return r, errors.New("опис оновлення: не названо версію бази")
	case !kitForm.MatchString(r.Kit.Name) || r.Kit.Size <= 0 || r.Kit.Unpacked <= 0 || !components.IsHash(r.Kit.SHA256):
		return r, errors.New("опис оновлення: немає розміру або SHA-256 комплекту")
	case len(r.Changes) == 0:
		return r, errors.New("опис оновлення: не сказано, що змінилося")
	}
	return r, nil
}

// Compare orders two versions of the form 1.2.3.
func Compare(a, b string) int {
	x, y := versionForm.FindStringSubmatch(a), versionForm.FindStringSubmatch(b)
	if x == nil || y == nil {
		return strings.Compare(a, b)
	}
	for i := 1; i <= 3; i++ {
		n, _ := strconv.Atoi(x[i])
		m, _ := strconv.Atoi(y[i])
		if n != m {
			return n - m
		}
	}
	return 0
}

// Fits says why this farm cannot take the release: an older one, too far a jump or a database it does not know.
func (r Release) Fits(installed, database string) error {
	switch {
	case Compare(r.Version, installed) <= 0:
		return ErrNewest
	case Compare(installed, r.From) < 0:
		return fmt.Errorf("версія %s оновлюється лише з %s або новішої. Встановіть спершу проміжну версію або повний інсталятор", r.Version, r.From)
	case r.Database < database:
		return fmt.Errorf("база цієї ферми новіша за версію %s, тому вона її не прочитає", r.Version)
	}
	return nil
}

func (r Release) kitFile(base string) components.File {
	return components.File{URL: base + r.Kit.Name, SHA256: r.Kit.SHA256, Size: r.Kit.Size}
}

// changed lists the installed parts this version brings anew.
func (r Release) changed(root string) []Part {
	out := []Part{}
	for _, p := range r.Parts {
		if mark := components.InstalledMark(root, p.ID); mark != "" && mark != p.Fingerprint {
			out = append(out, p)
		}
	}
	return out
}

// Describe makes the unsigned description of the program in dir, for cmd/release.
func Describe(dir, version, from, released, database string, changes []string) (Release, error) {
	r := Release{SchemaVersion: SchemaVersion, Version: version, Platform: Platform, Released: released, Changes: changes, From: from, Database: database, Parts: []Part{}}
	catalog, err := components.Load(dir)
	if err != nil {
		return r, err
	}
	for _, c := range catalog.Components {
		r.Parts = append(r.Parts, Part{ID: c.ID, Title: c.Title, Version: c.Version, License: c.License, Fingerprint: c.Fingerprint(), Download: c.DownloadBytes(), Unpacked: c.UnpackedBytes})
	}
	return r, nil
}

// kitEntry is a file a kit may carry: the two programs, the list and the version files.
func kitEntry(name string) bool {
	return name == ShellExe || name == CoreExe || name == components.PackName || components.VersionFile(name)
}

// CheckKit holds an unpacked kit to its own list and to the signed list of components.
func CheckKit(dir, version string, files []components.Placed) error {
	have := map[string]string{}
	for _, f := range files {
		if !kitEntry(f.Path) {
			return fmt.Errorf("%w (зайвий файл %s)", ErrDamaged, f.Path)
		}
		have[f.Path] = f.SHA256
	}
	for _, name := range []string{ShellExe, CoreExe, components.PackName} {
		if have[name] == "" {
			return fmt.Errorf("%w (немає %s)", ErrDamaged, name)
		}
	}
	pack, err := components.ReadPack(filepath.Join(dir, components.PackName))
	if err != nil {
		return fmt.Errorf("%w (%v)", ErrDamaged, err)
	}
	if pack.Version != version {
		return fmt.Errorf("%w (у комплекті версія %s замість %s)", ErrDamaged, pack.Version, version)
	}
	for _, f := range pack.Files {
		if have[f.Path] != f.SHA256 {
			return fmt.Errorf("%w (%s)", ErrDamaged, f.Path)
		}
	}
	_, err = components.Load(dir)
	return err
}

func readJSON(name string, v any) error {
	raw, err := os.ReadFile(name)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, v)
}
