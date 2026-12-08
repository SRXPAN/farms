//go:build windows

package doctor

import (
	"fmt"
	"path/filepath"
	"syscall"
	"unsafe"
)

var (
	kernel32           = syscall.NewLazyDLL("kernel32.dll")
	procGetDiskFreeExW = kernel32.NewProc("GetDiskFreeSpaceExW")
)

func diskFreeBytes(path string) (uint64, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return 0, err
	}
	ptr, err := syscall.UTF16PtrFromString(abs)
	if err != nil {
		return 0, err
	}

	var freeAvailable uint64
	var totalBytes uint64
	var totalFree uint64

	r1, _, callErr := procGetDiskFreeExW.Call(
		uintptr(unsafe.Pointer(ptr)),
		uintptr(unsafe.Pointer(&freeAvailable)),
		uintptr(unsafe.Pointer(&totalBytes)),
		uintptr(unsafe.Pointer(&totalFree)),
	)
	if r1 == 0 {
		return 0, fmt.Errorf("GetDiskFreeSpaceExW(%s): %w", abs, callErr)
	}
	return freeAvailable, nil
}
