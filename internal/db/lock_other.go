//go:build !windows

package db

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
)

// ErrDaemonAlreadyRunning indicates another factory worker process holds the exclusive daemon lock.
var ErrDaemonAlreadyRunning = errors.New("екземпляр демона factory вже запущено (data/factory.lock зайнято)")

// DaemonLock holds an exclusive OS-level file lock preventing split-brain worker runs.
type DaemonLock struct {
	file *os.File
}

// AcquireDaemonLock acquires a non-blocking exclusive flock on lockPath.
func AcquireDaemonLock(lockPath string) (*DaemonLock, error) {
	if err := os.MkdirAll(filepath.Dir(lockPath), 0o755); err != nil {
		return nil, fmt.Errorf("створення директорії для lock-файлу: %w", err)
	}
	f, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return nil, fmt.Errorf("відкриття lock-файлу %s: %w", lockPath, err)
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, ErrDaemonAlreadyRunning
		}
		return nil, fmt.Errorf("flock(%s): %w", lockPath, err)
	}
	return &DaemonLock{file: f}, nil
}

// Release unlocks and closes the daemon lock file.
func (l *DaemonLock) Release() error {
	if l == nil || l.file == nil {
		return nil
	}
	unlockErr := syscall.Flock(int(l.file.Fd()), syscall.LOCK_UN)
	closeErr := l.file.Close()
	l.file = nil
	return errors.Join(unlockErr, closeErr)
}
