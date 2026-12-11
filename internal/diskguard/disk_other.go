//go:build !windows

package diskguard

import (
	"fmt"
	"io/fs"
	"path/filepath"
	"syscall"
)

func FreeBytes(path string) (uint64, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return 0, err
	}
	var st syscall.Statfs_t
	if err := syscall.Statfs(abs, &st); err != nil {
		return 0, fmt.Errorf("statfs(%s): %w", abs, err)
	}
	return st.Bavail * uint64(st.Bsize), nil
}

func linked(info fs.FileInfo) bool { return info.Mode()&fs.ModeSymlink != 0 }
