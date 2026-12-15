package main

import "golang.org/x/sys/windows"

const addrInUse = windows.WSAEADDRINUSE

func openBrowser(url string) error {
	target, err := windows.UTF16PtrFromString(url)
	if err != nil {
		return err
	}
	return windows.ShellExecute(0, nil, target, nil, nil, windows.SW_SHOWNORMAL)
}
