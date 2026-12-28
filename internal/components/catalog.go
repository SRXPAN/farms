// Package components turns a bare Setup into a working farm: it reads the signed list of programs, voices and Python
// packages, downloads them from their publishers, checks every byte, swaps them in and repairs one of them on request.
package components

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// CatalogPath and SignaturePath are the list of components of this version, next to the other version files.
const (
	CatalogPath   = "config/components.json"
	SignaturePath = "config/components.json.sig"
	stateDir      = "tools/.components"
	SchemaVersion = 1
)

// Kinds of components.
const (
	KindArchive   = "archive"    // files picked out of archives replace one folder
	KindFiles     = "files"      // single files placed into a shared folder
	KindPythonEnv = "python_env" // wheels unpacked into the environment of one adapter
)

// publicKey checks the list and the updates. A test build replaces it with -ldflags -X. The private half never enters the repository or the package (docs/DESKTOP_BUILD.md).
var publicKey = "cj8S67xNOUR0d54u0vygv3UahO8XtIZyJOjMmmXQ60w="

// ErrUntrusted stops everything: a list nobody signed must not name a file to run.
var ErrUntrusted = errors.New("перелік компонентів не підтверджено підписом. Перевстановіть програму з офіційного файла")

// Catalog is the signed list for one version of the program.
type Catalog struct {
	SchemaVersion int         `json:"schema_version"`
	Release       string      `json:"release"`
	Platform      string      `json:"platform"`
	Components    []Component `json:"components"`
}

// Component is one part a person installs, sees the terms of and repairs separately.
type Component struct {
	ID            string   `json:"id"`
	Title         string   `json:"title"`
	Purpose       string   `json:"purpose"`
	Version       string   `json:"version"`
	Kind          string   `json:"kind"`
	Target        string   `json:"target"`
	Required      bool     `json:"required"`
	Language      string   `json:"language,omitempty"` // a voice speaks it
	License       string   `json:"license"`
	LicenseURL    string   `json:"license_url"`
	SourceURL     string   `json:"source_url"`
	Notice        string   `json:"notice,omitempty"` // a condition the buyer must see before the download
	Needs         []string `json:"needs,omitempty"`
	LockSHA256    string   `json:"lock_sha256,omitempty"` // uv.lock of the adapter the packages were taken from
	Check         []string `json:"check,omitempty"`       // arguments of a first run, before the part is put in place
	UnpackedBytes int64    `json:"unpacked_bytes"`
	Files         []File   `json:"files"`
}

// File is one download.
type File struct {
	URL    string            `json:"url"`
	SHA256 string            `json:"sha256"`
	Size   int64             `json:"size"`
	Name   string            `json:"name,omitempty"`  // KindFiles: the name inside of Target
	Strip  string            `json:"strip,omitempty"` // KindArchive: take everything below this folder
	Pick   map[string]string `json:"pick,omitempty"`  // KindArchive: entry -> name inside of Target
}

// DownloadBytes is the size of all files of one component.
func (c Component) DownloadBytes() int64 {
	var n int64
	for _, f := range c.Files {
		n += f.Size
	}
	return n
}

// Fingerprint changes with any detail of the component, so an update of the list shows what has to be installed again.
func (c Component) Fingerprint() string {
	raw, _ := json.Marshal(c)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// Find returns a component by its identifier.
func (c Catalog) Find(id string) (Component, bool) {
	i := slices.IndexFunc(c.Components, func(x Component) bool { return x.ID == id })
	if i < 0 {
		return Component{}, false
	}
	return c.Components[i], true
}

// Load reads the list under root and refuses it without a valid signature.
func Load(root string) (Catalog, error) {
	return loadSigned(root, publicKey)
}

func loadSigned(root, key string) (Catalog, error) {
	raw, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(CatalogPath)))
	if err != nil {
		return Catalog{}, fmt.Errorf("немає переліку компонентів: %w", err)
	}
	sig, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(SignaturePath)))
	if err != nil {
		return Catalog{}, ErrUntrusted
	}
	if !VerifySignature(raw, sig, key) {
		return Catalog{}, ErrUntrusted
	}
	return Parse(raw)
}

// VerifySignature checks an Ed25519 signature in base64. Line ends do not matter: Git may rewrite them in a checkout.
func VerifySignature(raw, sig []byte, key string) bool {
	pub, err := base64.StdEncoding.DecodeString(key)
	if err != nil || len(pub) != ed25519.PublicKeySize {
		return false
	}
	mark, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(sig)))
	return err == nil && ed25519.Verify(pub, Canonical(raw), mark)
}

// Canonical is the form that is signed and hashed: line ends of Unix.
func Canonical(raw []byte) []byte { return bytes.ReplaceAll(raw, []byte("\r\n"), []byte("\n")) }

// PublicKey is the key this build trusts.
func PublicKey() string { return publicKey }

var safeID = regexp.MustCompile(`^[a-z0-9_-]{1,64}$`)
var hexSHA = regexp.MustCompile(`^[0-9a-f]{64}$`)

// Parse decodes the list and checks everything the installer relies on.
func Parse(raw []byte) (Catalog, error) {
	var c Catalog
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&c); err != nil {
		return Catalog{}, fmt.Errorf("пошкоджений перелік компонентів: %w", err)
	}
	if c.SchemaVersion != SchemaVersion {
		return Catalog{}, fmt.Errorf("перелік компонентів має версію %d, програма знає %d. Оновіть програму", c.SchemaVersion, SchemaVersion)
	}
	seen := map[string]bool{}
	for _, x := range c.Components {
		if err := x.validate(seen); err != nil {
			return Catalog{}, fmt.Errorf("компонент %q: %w", x.ID, err)
		}
		seen[x.ID] = true
	}
	return c, nil
}

func (c Component) validate(seen map[string]bool) error {
	switch {
	case !safeID.MatchString(c.ID) || seen[c.ID]:
		return errors.New("некоректний або повторений ідентифікатор")
	case c.Kind != KindArchive && c.Kind != KindFiles && c.Kind != KindPythonEnv:
		return fmt.Errorf("невідомий вид %q", c.Kind)
	case !safeTarget(c.Target):
		return fmt.Errorf("недозволена папка %q", c.Target)
	case c.License == "" || c.LicenseURL == "" || c.SourceURL == "":
		return errors.New("не названо ліцензію або джерело")
	case len(c.Files) == 0 || c.UnpackedBytes <= 0:
		return errors.New("немає файлів або розміру")
	}
	for _, need := range c.Needs {
		if !seen[need] {
			return fmt.Errorf("потрібний компонент %q має стояти в переліку раніше", need)
		}
	}
	for _, f := range c.Files {
		u, err := url.Parse(f.URL)
		if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
			return fmt.Errorf("адреса має бути https: %q", f.URL)
		}
		if !hexSHA.MatchString(f.SHA256) || f.Size <= 0 {
			return fmt.Errorf("%s: немає розміру або SHA-256", path.Base(u.Path))
		}
		if c.Kind == KindFiles && !safeName(f.Name) || c.Kind == KindArchive && (f.Strip == "") == (len(f.Pick) == 0) {
			return fmt.Errorf("%s: не вказано, що брати", path.Base(u.Path))
		}
		for _, name := range f.Pick {
			if !safeName(name) {
				return fmt.Errorf("недозволене ім’я %q", name)
			}
		}
	}
	return nil
}

func safeName(name string) bool {
	return name != "" && name == path.Base(name) && !strings.ContainsAny(name, `\:`) && name != "." && name != ".."
}

// Only the folders of programs may be replaced. The data of the buyer is out of reach of any list.
func safeTarget(target string) bool {
	if target != path.Clean(target) || strings.ContainsAny(target, `\:`) || path.IsAbs(target) || strings.HasPrefix(target, stateDir) {
		return false
	}
	return strings.HasPrefix(target, "tools/") || strings.HasPrefix(target, "adapters/") && path.Base(target) == ".venv"
}
