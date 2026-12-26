//go:build !windows

package backup

import (
	"context"
	"os/exec"
	"syscall"
	"time"
)

func shellCommand(ctx context.Context, raw string) *exec.Cmd {
	return exec.CommandContext(ctx, "sh", "-c", raw)
}

// startTree runs cmd in its own process group, so a timeout also ends the children of the shell.
func startTree(cmd *exec.Cmd) (stop func(), err error) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	kill := func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.Cancel = kill
	cmd.WaitDelay = 5 * time.Second
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return func() { _ = kill() }, nil
}
