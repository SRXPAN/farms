package devices

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"farms/internal/config"
	"farms/internal/events"
	"farms/internal/models"
	"farms/internal/orchestrator"
	"farms/internal/runner"
	"farms/internal/toolchain"
)

// ToolAvailability reports resolved executable paths for adb and scrcpy (empty when absent).
func ToolAvailability(root string, cfg config.Config) (adbBin, scrcpyBin string) {
	layout := toolchain.Resolve(root)
	androidCfg, _ := cfg.Android()
	adbBin = resolveExecutable(layout, "adb", androidCfg.ADBPath)
	scrcpyBin = resolveExecutable(layout, "scrcpy", androidCfg.ScrcpyPath)
	return adbBin, scrcpyBin
}

func resolveExecutable(layout toolchain.Layout, name, override string) string {
	if strings.TrimSpace(override) != "" {
		if st, err := os.Stat(override); err == nil && !st.IsDir() {
			return override
		}
		if p, _, err := layout.LookPath(override); err == nil {
			return p
		}
		return ""
	}
	p, _, err := layout.LookPath(name)
	if err != nil {
		return ""
	}
	return p
}

func defaultExecute(
	ctx context.Context,
	root, adbBin string,
	locks []orchestrator.LockKey,
	beforePublish func(context.Context) error,
	jobID string,
	payload map[string]any,
) (map[string]any, error) {
	dir := filepath.Join(root, "adapters", "publisher", "adb_android")
	manifest, err := runner.LoadManifest(filepath.Join(dir, "adapter.json"))
	if err != nil {
		return nil, err
	}
	tempDir := filepath.Join(root, "temp")
	if err := os.MkdirAll(tempDir, 0o700); err != nil {
		return nil, err
	}
	work, err := os.MkdirTemp(tempDir, "adb-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(work)

	var committed bool
	var before fnWrap
	if beforePublish != nil {
		before = func(ctx context.Context) error {
			if committed {
				return errors.New("повторна спроба відправлення")
			}
			if err := beforePublish(ctx); err != nil {
				return err
			}
			committed = true
			return os.WriteFile(filepath.Join(work, "approved"), []byte("ok"), 0o600)
		}
	}

	r := runner.New(nil, nil, events.NewRedactor(), slog.New(slog.NewTextHandler(io.Discard, nil))).
		WithToolchain(toolchain.Resolve(root))
	call := runner.Call{
		BeforePublish: before,
		Manifest:      manifest,
		AdapterDir:    dir,
		Locks:         locks,
		Env:           cleanEnv(adbBin),
		Request: models.AdapterRequest{
			JobID:         jobID,
			Stage:         models.StagePublisher,
			SchemaVersion: "1.1",
			Workdir:       work,
			Payload:       payload,
		},
	}
	out, execErr := r.Execute(ctx, call)
	var data map[string]any
	if out.Result != nil && out.Result.Data != nil {
		data = out.Result.Data
	}
	if data == nil {
		data = map[string]any{}
	}
	if _, hasReason := data["reason"]; !hasReason && out.ErrorReason != "" {
		data["reason"] = out.ErrorReason
	}
	if execErr != nil {
		return data, execErr
	}
	if payload["action"] == "publish" && beforePublish != nil && !committed {
		return data, errors.New("відправлення на пристрої не дійшло до commit point")
	}
	return data, nil
}

type fnWrap = func(context.Context) error

func cleanEnv(adbBin string) []string {
	var env []string
	for _, kv := range os.Environ() {
		k, _, _ := strings.Cut(strings.ToUpper(kv), "=")
		if strings.Contains(k, "PROXY") || strings.Contains(k, "TOKEN") || strings.Contains(k, "SECRET") ||
			strings.Contains(k, "PASSWORD") || strings.HasSuffix(k, "_KEY") {
			continue
		}
		env = append(env, kv)
	}
	if adbBin != "" {
		env = append(env, "ADB_PATH="+adbBin)
	}
	return env
}

func parseTelemetry(data map[string]any) (*int, *float64) {
	var bat *int
	var temp *float64
	if raw, ok := data["battery_pct"].(float64); ok {
		v := int(raw)
		bat = &v
	}
	if raw, ok := data["temperature_c"].(float64); ok {
		v := raw
		temp = &v
	}
	return bat, temp
}
