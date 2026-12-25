package devices

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"

	"farms/internal/config"
)

// BuildScrcpyCommand validates the ADB serial, resolves scrcpy (preferring tools/scrcpy/),
// and returns an unstarted *exec.Cmd ready for execution or unit-test inspection.
func BuildScrcpyCommand(root string, cfg config.Config, serial string) (*exec.Cmd, error) {
	s := strings.TrimSpace(serial)
	if s == "" || strings.HasPrefix(s, "-") || !safeSerialPattern.MatchString(s) {
		return nil, fmt.Errorf("некоректний ADB serial %q", serial)
	}
	_, scrcpyBin := ToolAvailability(root, cfg)
	if scrcpyBin == "" {
		return nil, errors.New("scrcpy не встановлено: запустіть scripts/install_android_tools.ps1 -Download (tools/scrcpy/), додайте scrcpy у PATH або вкажіть SCRCPY_PATH у .env")
	}
	return exec.Command(scrcpyBin, "-s", s), nil
}

// OpenScreen launches `scrcpy -s <serial>` in a detached window for manual calibration or inspection.
func OpenScreen(_ context.Context, root string, cfg config.Config, serial string) error {
	cmd, err := BuildScrcpyCommand(root, cfg, serial)
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("не вдалося запустити scrcpy: %w", err)
	}
	go func() {
		_ = cmd.Wait()
	}()
	return nil
}
