//go:build windows

package db

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"golang.org/x/sys/windows"
)

// ErrDaemonAlreadyRunning indicates another factory worker process holds the exclusive daemon lock.
var ErrDaemonAlreadyRunning = errors.New("екземпляр демона factory вже запущено (data/factory.lock зайнято)")

// DaemonLock holds an exclusive OS-level file lock preventing split-brain worker runs.
type DaemonLock struct {
	file   *os.File
	handle windows.Handle
}

// AcquireDaemonLock acquires a non-blocking exclusive lock on lockPath via Win32 LockFileEx.
func AcquireDaemonLock(lockPath string) (*DaemonLock, error) {
	if err := os.MkdirAll(filepath.Dir(lockPath), 0o755); err != nil {
		return nil, fmt.Errorf("створення директорії для lock-файлу: %w", err)
	}
	f, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return nil, fmt.Errorf("відкриття lock-файлу %s: %w", lockPath, err)
	}

	h := windows.Handle(f.Fd())
	var ol windows.Overlapped
	flags := uint32(windows.LOCKFILE_EXCLUSIVE_LOCK | windows.LOCKFILE_FAIL_IMMEDIATELY)
	if err := windows.LockFileEx(h, flags, 0, 1, 0, &ol); err != nil {
		_ = f.Close()
		if errors.Is(err, windows.ERROR_LOCK_VIOLATION) {
			return nil, ErrDaemonAlreadyRunning
		}
		return nil, fmt.Errorf("LockFileEx(%s): %w", lockPath, err)
	}

	return &DaemonLock{file: f, handle: h}, nil
}

// Release unlocks and closes the daemon lock file.
func (l *DaemonLock) Release() error {
	if l == nil || l.file == nil {
		return nil
	}
	var ol windows.Overlapped
	unlockErr := windows.UnlockFileEx(l.handle, 0, 1, 0, &ol)
	closeErr := l.file.Close()
	l.file = nil
	if unlockErr != nil && !errors.Is(unlockErr, windows.ERROR_NOT_LOCKED) {
		return errors.Join(unlockErr, closeErr)
	}
	return closeErr
}
