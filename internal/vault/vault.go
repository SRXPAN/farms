// Package vault keeps the credentials of a farm in a file only its owner can open.
//
// The personal file is sealed by Windows (DPAPI) for the account that saved the keys: a copy of it is useless on
// another computer and to another person. A background service runs under its own account and cannot open that file,
// so it gets a second one, and only after the owner has asked for it. That copy is sealed for this computer and
// guarded by its access list.
package vault

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"
)

var (
	// ErrUnsupported means the system has no protected storage; the keys stay in .env.
	ErrUnsupported = errors.New("захищене сховище ключів працює лише у Windows")
	// ErrOtherUser means the file is intact but belongs to another account or another computer.
	ErrOtherUser = errors.New("ключі збережено іншим користувачем Windows або на іншому комп’ютері")
	// ErrDamaged means the file is not a vault.
	ErrDamaged = errors.New("файл захищених ключів пошкоджено")
)

const version = 1

type sealed struct {
	Version int    `json:"version"`
	Scope   string `json:"scope"` // user | service
	Owner   string `json:"owner"` // security ID of the account that saved it
	Data    []byte `json:"data"`
}

// Path is the personal file of a farm whose parameters live in envPath.
func Path(envPath string) string { return envPath + ".vault" }

// ServicePath is the copy for a background service.
func ServicePath(envPath string) string { return envPath + ".vault-service" }

// Exists reports whether the farm keeps its keys in the vault.
func Exists(envPath string) bool {
	_, err := os.Lstat(Path(envPath))
	return err == nil
}

// HasService reports whether a background service got its copy.
func HasService(envPath string) bool {
	_, err := os.Lstat(ServicePath(envPath))
	return err == nil
}

// Read returns the keys. A farm without a vault has none. The copy of the service is used only when the personal file
// belongs to somebody else, which is the case for the service itself and for a task without a password (S4U).
func Read(envPath string) (map[string]string, error) {
	values, err := readFile(Path(envPath))
	if errors.Is(err, fs.ErrNotExist) {
		return map[string]string{}, nil
	}
	if err == nil {
		return values, nil
	}
	if copied, cErr := readFile(ServicePath(envPath)); cErr == nil {
		return copied, nil
	}
	return nil, err
}

// ReadOwn never falls back to the copy of the service: only the owner of the personal file may replace it.
func ReadOwn(envPath string) (map[string]string, error) {
	values, err := readFile(Path(envPath))
	if errors.Is(err, fs.ErrNotExist) {
		return map[string]string{}, nil
	}
	return values, err
}

func readFile(path string) (map[string]string, error) {
	raw, err := ReadFile(path)
	if err != nil {
		if errors.Is(err, fs.ErrPermission) {
			return nil, ErrOtherUser
		}
		return nil, err
	}
	var box sealed
	if json.Unmarshal(raw, &box) != nil || box.Version != version || len(box.Data) == 0 {
		return nil, ErrDamaged
	}
	plain, err := unseal(box.Data)
	if err != nil {
		if errors.Is(err, ErrUnsupported) {
			return nil, err
		}
		if owner := account(); owner != "" && owner == box.Owner && box.Scope == "user" {
			return nil, fmt.Errorf("%w: Windows не відкриває його для цього входу", ErrOtherUser)
		}
		return nil, ErrOtherUser
	}
	defer clear(plain)
	values := map[string]string{}
	if json.Unmarshal(plain, &values) != nil {
		return nil, ErrDamaged
	}
	return values, nil
}

// Write replaces the personal file and, when the service has a copy, that copy too. It never overwrites keys that this
// account cannot read. The caller holds Lock.
func Write(envPath string, values map[string]string) error {
	if _, err := ReadOwn(envPath); err != nil {
		return err
	}
	if err := writeFile(Path(envPath), values, "user"); err != nil {
		return err
	}
	if HasService(envPath) {
		return writeFile(ServicePath(envPath), values, "service")
	}
	return nil
}

// ShareWithService makes or removes the copy for the background service.
func ShareWithService(envPath string, on bool) error {
	if !on {
		return removeFile(ServicePath(envPath))
	}
	values, err := ReadOwn(envPath)
	if err != nil {
		return err
	}
	return writeFile(ServicePath(envPath), values, "service")
}

// Remove deletes both files, for a farm that returned its keys to .env.
func Remove(envPath string) error {
	return errors.Join(removeFile(ServicePath(envPath)), removeFile(Path(envPath)))
}

// SetAside moves a file nobody here can open out of the way, so new keys can be entered. The old one stays for its owner.
func SetAside(envPath string) error {
	if _, err := ReadOwn(envPath); err == nil {
		return errors.New("сховище ключів відкривається, починати заново не потрібно")
	}
	old := Path(envPath) + "-" + time.Now().Format("20060102-150405")
	if err := replace(Path(envPath), old); err != nil {
		return err
	}
	return removeFile(ServicePath(envPath))
}

func writeFile(path string, values map[string]string, scope string) error {
	plain, err := json.Marshal(values)
	if err != nil {
		return err
	}
	defer clear(plain)
	data, err := seal(plain, scope)
	if err != nil {
		return err
	}
	raw, err := json.Marshal(sealed{Version: version, Scope: scope, Owner: account(), Data: data})
	if err != nil {
		return err
	}
	return WriteAtomic(path, raw, func(tmp string) error { return protect(tmp, scope) })
}

// WriteAtomic writes a neighbour file, checks it and puts it in place: a crash leaves either the old or the new content.
func WriteAtomic(path string, raw []byte, prepare func(string) error) error {
	f, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*.part")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if prepare != nil {
		err = prepare(tmp)
	}
	if err == nil {
		_, err = f.Write(raw)
	}
	if err == nil {
		err = f.Sync()
	}
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}
	if back, err := os.ReadFile(tmp); err != nil || !bytes.Equal(back, raw) {
		return errors.Join(errors.New("записаний файл не збігається з даними"), err)
	}
	return replace(tmp, path)
}

// The file may be open for a moment in another part of the program.
func patiently(do func() error) error {
	err := do()
	for wait := 5 * time.Millisecond; err != nil && !errors.Is(err, fs.ErrNotExist) && wait < 700*time.Millisecond; wait *= 2 {
		time.Sleep(wait)
		err = do()
	}
	return err
}

func replace(from, to string) error { return patiently(func() error { return os.Rename(from, to) }) }

func removeFile(path string) error {
	err := patiently(func() error { return os.Remove(path) })
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}
