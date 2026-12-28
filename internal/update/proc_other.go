//go:build !windows

package update

import (
	"errors"
	"os/exec"
)

var errWindowsOnly = errors.New("оновлення готовими збірками працює лише у Windows")

func hide(*exec.Cmd) {}

func waitExit(int, func() bool) bool { return true }

type window struct{}

func openWindow(string, ...string) (*window, error) { return nil, errWindowsOnly }
func (*window) alive() bool                         { return false }
func (*window) end()                                {}
func (*window) free()                               {}

func onNextLogon(string, bool)         {}
func showVersion(string, string) error { return nil }
