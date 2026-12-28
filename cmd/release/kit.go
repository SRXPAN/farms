package main

import (
	"archive/zip"
	"bytes"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"farms/internal/components"
	"farms/internal/update"
	"farms/migrations"
)

// kit makes the signed update of a version from the files its Setup has been built with: three files for the published
// address and one file for a computer without a network.
func kit(root, dir, shell, version, from, key, out string) error {
	if dir == "" || shell == "" || version == "" || from == "" || out == "" {
		return errors.New("вкажіть -dir, -shell, -version, -from та -out")
	}
	private, err := readKey(key)
	if err != nil {
		return err
	}
	changes, err := update.Notes(filepath.Join(root, "desktop", "changes.json"), version)
	if err != nil {
		return err
	}
	names, err := fs.Glob(migrations.FS, "*.sql")
	if err != nil {
		return err
	}
	r, err := update.Describe(dir, version, from, time.Now().UTC().Format(time.DateOnly), slices.Max(names), changes)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		return err
	}
	r.Kit.Name = "Frankenstein-" + version + ".zip"
	archive := filepath.Join(out, r.Kit.Name)
	files, err := writeKit(archive, dir, shell, version)
	if err != nil {
		return err
	}
	if err := update.CheckKit(dir, version, files); err != nil {
		return err
	}
	for _, f := range files {
		r.Kit.Unpacked += f.Size
	}
	st, err := os.Stat(archive)
	if err != nil {
		return err
	}
	r.Kit.Size = st.Size()
	if r.Kit.SHA256, err = components.Hash(archive); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(r, "", " ")
	if err != nil {
		return err
	}
	sig := mark(private, raw)
	if _, err := update.Open(raw, sig); err != nil { // the check of the buyer, before anybody gets the file
		return err
	}
	if err := errors.Join(os.WriteFile(filepath.Join(out, update.ReleaseName), raw, 0o644), os.WriteFile(filepath.Join(out, update.SignatureName), sig, 0o644)); err != nil {
		return err
	}
	single := filepath.Join(out, "Frankenstein-Update-"+version+".zip")
	if err := writeSingle(single, archive, raw, sig); err != nil {
		return err
	}
	fmt.Printf("Оновлення %s: комплект %.1f МБ, база %s, файл %s\n", version, float64(r.Kit.Size)/(1<<20), r.Database, single)
	return nil
}

func readKey(name string) (ed25519.PrivateKey, error) {
	if name == "" {
		return nil, errors.New("вкажіть -key або FRANKENSTEIN_RELEASE_KEY")
	}
	text, err := os.ReadFile(name)
	if err != nil {
		return nil, err
	}
	seed, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(text)))
	if err != nil || len(seed) != ed25519.SeedSize {
		return nil, errors.New("файл ключа пошкоджено")
	}
	return ed25519.NewKeyFromSeed(seed), nil
}

func mark(key ed25519.PrivateKey, raw []byte) []byte {
	return []byte(base64.StdEncoding.EncodeToString(ed25519.Sign(key, components.Canonical(raw))) + "\n")
}

// writeKit packs the window, the core, the list and the files of the list.
func writeKit(archive, dir, shell, version string) ([]components.Placed, error) {
	pack, err := components.ReadPack(filepath.Join(dir, components.PackName))
	if err != nil {
		return nil, err
	}
	if pack.Version != version {
		return nil, fmt.Errorf("у package.json версія %s, а не %s", pack.Version, version)
	}
	entries := [][2]string{{update.ShellExe, shell}, {update.CoreExe, filepath.Join(dir, update.CoreExe)}, {components.PackName, filepath.Join(dir, components.PackName)}}
	for _, f := range pack.Files {
		entries = append(entries, [2]string{f.Path, filepath.Join(dir, filepath.FromSlash(f.Path))})
	}
	var files []components.Placed
	err = writeZip(archive, func(z *zip.Writer) error {
		for _, e := range entries {
			sum, err := components.Hash(e[1])
			if err != nil {
				return err
			}
			size, err := addFile(z, e[0], e[1], zip.Deflate)
			if err != nil {
				return err
			}
			files = append(files, components.Placed{Path: e[0], Size: size, SHA256: sum})
		}
		return nil
	})
	return files, err
}

// writeSingle puts the description, its signature and the kit into one file. The kit is compressed already.
func writeSingle(name, archive string, raw, sig []byte) error {
	return writeZip(name, func(z *zip.Writer) error {
		for _, e := range []struct {
			name string
			raw  []byte
		}{{update.ReleaseName, raw}, {update.SignatureName, sig}} {
			w, err := z.CreateHeader(&zip.FileHeader{Name: e.name, Method: zip.Store})
			if err != nil {
				return err
			}
			if _, err := io.Copy(w, bytes.NewReader(e.raw)); err != nil {
				return err
			}
		}
		_, err := addFile(z, update.KitName, archive, zip.Store)
		return err
	})
}

func writeZip(name string, fill func(*zip.Writer) error) error {
	out, err := os.Create(name)
	if err != nil {
		return err
	}
	z := zip.NewWriter(out)
	return errors.Join(fill(z), z.Close(), out.Close())
}

func addFile(z *zip.Writer, name, from string, method uint16) (int64, error) {
	in, err := os.Open(from)
	if err != nil {
		return 0, err
	}
	defer in.Close()
	w, err := z.CreateHeader(&zip.FileHeader{Name: name, Method: method})
	if err != nil {
		return 0, err
	}
	return io.Copy(w, in)
}
