//go:build !windows

package backup

import (
	"context"
	"os/exec"
)

func shellCommand(ctx context.Context, raw string) *exec.Cmd {
	return exec.CommandContext(ctx, "sh", "-c", raw)
}
