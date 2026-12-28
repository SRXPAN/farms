package devices

import (
	"context"
	"errors"
	"os"
	"path/filepath"

	"farms/internal/config"
	"farms/internal/db"
	"farms/internal/programs"
)

// CheckSingBox asks the chosen sing-box whether it understands the settings the farm writes for it. The example is made
// by the same code as the real ones, with a proxy that does not exist. No port is opened.
func CheckSingBox(ctx context.Context, root, exe string) error {
	temp := filepath.Join(root, "temp")
	if err := os.MkdirAll(temp, 0o700); err != nil {
		return err
	}
	work, err := os.MkdirTemp(temp, "singbox-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)
	cfg := config.Config{Extras: map[string]string{"PROXY_SAMPLE_A": "socks5://user:pass@127.0.0.1:9", "PROXY_SAMPLE_B": "https://user:pass@127.0.0.1:9"}}
	plan, err := BuildSingBoxConfig(work, cfg, []db.AndroidDevice{{ID: "a", ProxyEnvKey: "PROXY_SAMPLE_A"}, {ID: "b", ProxyEnvKey: "PROXY_SAMPLE_B"}})
	if err != nil {
		return err
	}
	if _, err := programs.Run(ctx, root, exe, "check", "-c", plan.ConfigPath); err != nil {
		return errors.New("ця версія sing-box не розуміє налаштувань програми. Виберіть іншу версію")
	}
	return nil
}
