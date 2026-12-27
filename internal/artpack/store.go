package artpack

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"time"

	"farms/internal/rights"
)

type Edition struct {
	Pack    Pack         `json:"pack"`
	Key     string       `json:"key"`
	Version int          `json:"version"`
	Status  string       `json:"status"`
	Grant   rights.Grant `json:"grant"`
	// Coverage counts the different drawings of every role, without the main set and without recoloured copies.
	Coverage map[string]int `json:"coverage"`
}

func (e Edition) Choice() string { return "art_" + e.Key[:24] }
func (e Edition) Allowed(platforms ...string) error {
	if e.Status != "approved" || e.Grant.Kind == "" || e.Grant.Kind == rights.Denied || e.Pack.Key() != e.Key {
		return errors.New("набір не схвалено для цього бренду")
	}
	if why := rights.Decide("", "", &e.Grant).Covers(platforms...); why != "" {
		return errors.New(why)
	}
	return nil
}

// Credit travels with a scene. The private document reference stays in SQLite.
type Credit struct {
	Key       string   `json:"key"`
	Character string   `json:"character"`
	Revision  int      `json:"revision"`
	Origin    Origin   `json:"origin"`
	Kind      string   `json:"kind"`
	Platforms []string `json:"platforms,omitempty"`
	ProofHash string   `json:"proof_sha256"`
	Layers    []File   `json:"layers"`
	Fallback  string   `json:"fallback,omitempty"`
}

func (e Edition) Credit() Credit {
	return Credit{Key: e.Key, Character: e.Pack.ID, Revision: e.Pack.Revision, Origin: e.Pack.Origin, Kind: e.Grant.Kind, Platforms: e.Grant.Platforms, ProofHash: Hash([]byte(e.Grant.Proof))}
}

func (p Pack) meta() []byte {
	b, _ := json.Marshal(map[string]any{"width": p.Width, "height": p.Height, "neck": p.Neck, "id": p.ID, "name": p.Name})
	return b
}

func (p Pack) Verify(root string) error {
	dir := Dir(root, p.Key())
	if st, err := os.Lstat(dir); err != nil || !st.IsDir() {
		return ErrPack
	}
	files, err := os.ReadDir(dir)
	if err != nil || len(files) != 1+len(p.Files) {
		return errors.New("відсутні файли набору маскота")
	}
	for _, f := range append(slices.Clone(p.Files), File{Name: "mascot.json", SHA: Hash(p.meta()), Size: len(p.meta())}) {
		path := filepath.Join(dir, f.Name)
		st, err := os.Lstat(path)
		if err == nil && st.Mode().IsRegular() && st.Size() == int64(f.Size) {
			if raw, err := os.ReadFile(path); err == nil && Hash(raw) == f.SHA {
				continue
			}
		}
		return fmt.Errorf("змінено шар %s", f.Name)
	}
	return nil
}

// Publish a content-addressed, non-discoverable subdirectory. A crash before DB insert can only
// leave an unreferenced complete version which a subsequent identical import can reuse.
func (p Pack) Save(root string, files map[string][]byte) error {
	dir := Dir(root, p.Key())
	if err := p.Validate(); err != nil {
		return err
	}
	if _, err := os.Lstat(dir); err == nil {
		return p.Verify(root)
	}
	parent := filepath.Dir(dir)
	if err := os.MkdirAll(parent, 0700); err != nil {
		return err
	}
	if st, err := os.Lstat(parent); err != nil || !st.IsDir() {
		return ErrPack
	}
	sweep(parent)
	tmp, err := os.MkdirTemp(parent, unfinished)
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	for name, b := range files {
		if f, ok := p.Lookup(name); !ok || Hash(b) != f.SHA {
			return ErrPack
		}
		if err := keep(filepath.Join(tmp, name), b); err != nil {
			return err
		}
	}
	if len(files) != len(p.Files) {
		return ErrPack
	}
	if err = keep(filepath.Join(tmp, "mascot.json"), p.meta()); err != nil {
		return err
	}
	if err = os.Rename(tmp, dir); err != nil {
		return p.Verify(root)
	}
	return nil
}

const unfinished = ".import-"

// keep writes one layer so that a power cut after the rename cannot leave an empty file.
func keep(path string, raw []byte) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	_, err = f.Write(raw)
	return errors.Join(err, f.Sync(), f.Close())
}

// sweep removes what a crash left behind. A fresh directory may belong to an import that still runs.
func sweep(parent string) {
	left, _ := filepath.Glob(filepath.Join(parent, unfinished+"*"))
	for _, dir := range left {
		if st, err := os.Lstat(dir); err == nil && st.IsDir() && time.Since(st.ModTime()) > time.Hour {
			_ = os.RemoveAll(dir)
		}
	}
}
