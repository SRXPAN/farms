//go:build !windows

package server

import "syscall"

func capacityGB(root string) float64 {
	var stat syscall.Statfs_t
	if err := syscall.Statfs(root, &stat); err != nil {
		return 0
	}
	return float64(stat.Blocks) * float64(stat.Bsize) / (1 << 30)
}
