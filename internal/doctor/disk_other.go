//go:build !windows

package doctor

import (
	"fmt"
	"path/filepath"
	"syscall"
)

func diskFreeBytes(path string) (uint64, error) {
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
