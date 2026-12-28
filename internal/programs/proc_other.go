//go:build !windows

package programs

import "os/exec"

func Hide(*exec.Cmd) {}

func Desktop() bool { return false }
