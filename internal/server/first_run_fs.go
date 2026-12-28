package server

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"
)

// copyFileExclusive writes a verified temp file in the destination directory and publishes it without replacing any existing file.
func copyFileExclusive(from, to, wantSum string) error {
	src, err := os.Open(from)
	if err != nil {
		return err
	}
	defer src.Close()
	return publishExclusive(to, wantSum, func(w io.Writer) error {
		_, err := io.Copy(w, src)
		return err
	})
}

func writeBytesExclusive(to string, data []byte) error {
	return publishExclusive(to, bytesSum(data), func(w io.Writer) error {
		_, err := w.Write(data)
		return err
	})
}

func publishExclusive(to, wantSum string, fill func(io.Writer) error) error {
	dir := filepath.Dir(to)
	tmp, err := os.CreateTemp(dir, ".frank-export-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	defer func() { _ = os.Remove(tmpPath) }()

	if err := fill(tmp); err == nil {
		err = tmp.Sync()
	}
	if closed := tmp.Close(); err == nil {
		err = closed
	}
	if err != nil {
		return err
	}
	if wantSum != "" {
		if got, err := fileSum(tmpPath); err != nil || got != wantSum {
			return errors.New("копія не збігається")
		}
	}
	if err := os.Link(tmpPath, to); err == nil {
		return nil
	} else if errors.Is(err, os.ErrExist) {
		return os.ErrExist
	}
	// Fallback for filesystems without hardlink support: O_EXCL guarantees non-replacing creation.
	dst, err := os.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	tmpRead, err := os.Open(tmpPath)
	if err != nil {
		_ = dst.Close()
		_ = os.Remove(to)
		return err
	}
	_, copyErr := io.Copy(dst, tmpRead)
	_ = tmpRead.Close()
	if copyErr == nil {
		copyErr = dst.Sync()
	}
	if closeErr := dst.Close(); copyErr == nil {
		copyErr = closeErr
	}
	if copyErr != nil {
		_ = os.Remove(to)
		return copyErr
	}
	if wantSum != "" {
		if got, err := fileSum(to); err != nil || got != wantSum {
			_ = os.Remove(to)
			return errors.New("копія не збігається")
		}
	}
	return nil
}

func bytesSum(data []byte) string {
	h := sha256.Sum256(data)
	return fmt.Sprintf("%x", h[:])
}

func fileSum(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", h.Sum(nil)), nil
}

// safeFileName keeps the title readable in any alphabet and legal in Windows.
func safeFileName(title string) string {
	name := strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || strings.ContainsRune(`<>:"/\|?*`, r) {
			return ' '
		}
		return r
	}, title)
	name = strings.Join(strings.Fields(name), " ")
	if r := []rune(name); len(r) > 80 {
		name = string(r[:80])
	}
	name = strings.Trim(name, ". ")
	stem, _, _ := strings.Cut(strings.ToUpper(name), ".")
	reserved := stem == "CON" || stem == "PRN" || stem == "AUX" || stem == "NUL" ||
		len(stem) == 4 && (strings.HasPrefix(stem, "COM") || strings.HasPrefix(stem, "LPT")) && stem[3] >= '0' && stem[3] <= '9'
	if name == "" || reserved {
		return strings.TrimSpace("Відео " + time.Now().Format("2006-01-02") + " " + name)
	}
	return name
}
