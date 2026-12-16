package server

import "golang.org/x/sys/windows"

func capacityGB(root string) float64 {
	path, err := windows.UTF16PtrFromString(root)
	if err != nil {
		return 0
	}
	var total uint64
	if err := windows.GetDiskFreeSpaceEx(path, nil, &total, nil); err != nil {
		return 0
	}
	return float64(total) / (1 << 30)
}
