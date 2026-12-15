package devices

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"

	"farms/internal/config"
)

// OpenScreen launches `scrcpy -s <serial>` in a detached window for manual calibration or inspection.
func OpenScreen(_ context.Context, root string, cfg config.Config, serial string) error {
	s := strings.TrimSpace(serial)
	if s == "" || strings.HasPrefix(s, "-") || !safeSerialPattern.MatchString(s) {
		return fmt.Errorf("некоректний ADB serial %q", serial)
	}
	_, scrcpyBin := ToolAvailability(root, cfg)
	if scrcpyBin == "" {
		return errors.New("scrcpy не встановлено: додайте scrcpy у PATH або SCRCPY_PATH у .env")
	}
	cmd := exec.Command(scrcpyBin, "-s", s)
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("не вдалося запустити scrcpy: %w", err)
	}
	go func() {
		_ = cmd.Wait()
	}()
	return nil
}
