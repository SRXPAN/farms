//go:build windows

package backup

import (
	"context"
	"os/exec"
	"syscall"
)

func shellCommand(ctx context.Context, raw string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "cmd.exe")
	cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: `cmd.exe /C ` + raw}
	return cmd
}
