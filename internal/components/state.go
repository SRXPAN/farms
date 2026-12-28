package components

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Condition is what the disk says about one component.
type Condition string

const (
	Absent   Condition = "absent"
	Ready    Condition = "ready"
	Outdated Condition = "outdated" // installed from an older list
	Broken   Condition = "broken"
)

// installed is the note about a finished installation: what was put where.
type installed struct {
	ID          string    `json:"id"`
	Version     string    `json:"version"`
	Fingerprint string    `json:"fingerprint"`
	InstalledAt time.Time `json:"installed_at"`
	Files       []placed  `json:"files"`
}

func (m *Manager) statePath(id string) string {
	return filepath.Join(m.root, filepath.FromSlash(stateDir), id+".json")
}

func (m *Manager) readState(id string) (installed, error) {
	var s installed
	raw, err := os.ReadFile(m.statePath(id))
	if err == nil {
		err = json.Unmarshal(raw, &s)
	}
	return s, err
}

func (m *Manager) writeState(s installed) error {
	raw, err := json.Marshal(s)
	if err != nil {
		return err
	}
	return writeAtomic(m.statePath(s.ID), raw)
}

func writeAtomic(name string, raw []byte) error {
	if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
		return diskError(err)
	}
	part := name + ".part"
	if err := writeSynced(part, raw); err != nil {
		return err
	}
	return diskError(rename(part, name))
}

// writeSynced returns when the bytes are on the disk: a rename that outlives a power cut must not name an empty file.
func writeSynced(name string, raw []byte) error {
	f, err := os.Create(name)
	if err != nil {
		return diskError(err)
	}
	_, err = f.Write(raw)
	return diskError(errors.Join(err, f.Sync(), f.Close()))
}

// Inspect compares the disk with the note of the installation. deep reads every byte, otherwise sizes are enough.
func (m *Manager) Inspect(c Component, deep bool) (Condition, string) {
	s, err := m.readState(c.ID)
	if errors.Is(err, os.ErrNotExist) {
		return Absent, ""
	}
	if err != nil {
		return Broken, "нотатка про встановлення пошкоджена"
	}
	bad, first := 0, ""
	for _, f := range s.Files {
		full := filepath.Join(m.root, filepath.FromSlash(c.Target), filepath.FromSlash(f.Path))
		info, err := os.Lstat(full)
		ok := err == nil && info.Mode().IsRegular() && info.Size() == f.Size
		if ok && deep {
			sum, err := hashFile(full)
			ok = err == nil && sum == f.SHA256
		}
		if !ok {
			if bad++; first == "" {
				first = filepath.Base(full)
			}
		}
	}
	if bad > 0 {
		return Broken, fmt.Sprintf("пошкоджених або зниклих файлів: %d, перший — %s", bad, first)
	}
	if c.Kind == KindPythonEnv && !m.pythonInPlace(c) {
		return Broken, "папку програми перенесено, середовище треба зібрати знову"
	}
	if s.Fingerprint != c.Fingerprint() {
		return Outdated, "встановлено версію " + s.Version
	}
	return Ready, ""
}

// An environment remembers the full path of its Python, so a moved data folder needs it to be built again.
func (m *Manager) pythonInPlace(c Component) bool {
	raw, err := os.ReadFile(filepath.Join(m.root, filepath.FromSlash(c.Target), "pyvenv.cfg"))
	if err != nil {
		return false
	}
	for line := range strings.Lines(string(raw)) {
		if key, value, ok := strings.Cut(line, "="); ok && strings.TrimSpace(key) == "home" {
			return strings.EqualFold(filepath.Clean(strings.TrimSpace(value)), filepath.Dir(m.python()))
		}
	}
	return false
}

// recoverSwaps ends a replacement the power cut interrupted: the old part returns if the new one did not arrive.
func (m *Manager) recoverSwaps() {
	for _, c := range m.catalog.Components {
		target := filepath.Join(m.root, filepath.FromSlash(c.Target))
		if c.Kind != KindFiles {
			settle(target)
			continue
		}
		for _, f := range c.Files {
			settle(filepath.Join(target, f.Name))
		}
	}
	_ = os.RemoveAll(m.stageDir())
}

func settle(target string) {
	old := target + ".old"
	if _, err := os.Lstat(old); err != nil {
		return
	}
	if _, err := os.Lstat(target); errors.Is(err, os.ErrNotExist) {
		_ = rename(old, target)
		return
	}
	_ = os.RemoveAll(old)
}

// swap puts fresh in place of target. A failure leaves the old part where it was.
func swap(fresh, target string) error {
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return diskError(err)
	}
	settle(target)
	old := target + ".old"
	had := true
	if err := rename(target, old); errors.Is(err, os.ErrNotExist) {
		had = false
	} else if err != nil {
		return fmt.Errorf("файли зараз використовує інша робота. Дочекайтеся її завершення й повторіть: %w", err)
	}
	if err := rename(fresh, target); err != nil {
		if had {
			_ = rename(old, target)
		}
		return diskError(err)
	}
	if had {
		_ = os.RemoveAll(old)
	}
	return nil
}

// rename waits a moment for an antivirus that still reads a file we have just written.
func rename(from, to string) error {
	var err error
	for try := range 12 {
		if err = os.Rename(from, to); err == nil || errors.Is(err, os.ErrNotExist) {
			return err
		}
		time.Sleep(time.Duration(try+1) * 40 * time.Millisecond)
	}
	return err
}
