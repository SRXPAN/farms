//go:build !windows

package main

// runDaemonService is Windows-only; elsewhere the daemon always runs in the foreground.
func runDaemonService([]string) (code int, handled bool) { return 0, false }
