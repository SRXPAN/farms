package doctor

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"farms/internal/config"
	"farms/internal/toolchain"
	"farms/internal/vault"
)

var runtimeDirs = []string{"data", "temp", "logs", "backups"}

func checkEnvAndSystem(ctx context.Context, deps Deps, root, envPath string) []Check {
	var checks []Check

	cfg, err := config.Load(envPath)
	if err != nil {
		detail := err.Error()
		if errors.Is(err, config.ErrEnvMissing) {
			detail = fmt.Sprintf("%s — виконай `Copy-Item .env.example .env`", envPath)
		}
		checks = append(checks, Check{
			Name:     ".env",
			Status:   StatusFAIL,
			Detail:   detail,
			Required: true,
		})
		checks = append(checks,
			Check{Name: "config", Status: StatusSKIP, Detail: "пропущено: відсутній або невалідний .env", Required: true},
			Check{Name: "gpu", Status: StatusSKIP, Detail: "пропущено: відсутній або невалідний .env", Required: false},
			Check{Name: "ctranslate2", Status: StatusSKIP, Detail: "пропущено: відсутній або невалідний .env", Required: false},
			Check{Name: "llm", Status: StatusSKIP, Detail: "пропущено: відсутній або невалідний .env", Required: false},
			Check{Name: "telegram", Status: StatusSKIP, Detail: "відсутній .env"},
			Check{Name: "disk", Status: StatusSKIP, Detail: "пропущено: відсутній або невалідний .env", Required: true},
		)
		checks = append(checks, checkRuntimeDirs(root)...)
		return checks
	}

	checks = append(checks, checkNames(cfg, envPath))
	if vault.Supported {
		checks = append(checks, checkKeys(cfg, envPath))
	}

	valErrs := cfg.Validate()
	if len(valErrs) == 0 {
		checks = append(checks, Check{
			Name:     "config",
			Status:   StatusOK,
			Detail:   fmt.Sprintf("усі параметри валідні (device=%s, provider=%s)", cfg.HardwareDevice, cfg.LLMProvider),
			Required: true,
		})
	} else {
		for i, vErr := range valErrs {
			name := "config"
			if len(valErrs) > 1 {
				name = fmt.Sprintf("config[%d]", i+1)
			}
			checks = append(checks, Check{
				Name:     name,
				Status:   StatusFAIL,
				Detail:   vErr.Error(),
				Required: true,
			})
		}
	}

	layout := toolchain.Resolve(root)
	tasks := []func() []Check{
		func() []Check { return growthChecks(cfg) },
		func() []Check { return checkAndroidTools(ctx, deps, layout, cfg) },
		func() []Check { return []Check{checkGPU(ctx, deps, cfg)} },
		func() []Check { return []Check{checkCTranslate2(ctx, deps, layout, cfg)} },
		func() []Check { return []Check{checkWhisperVulkan(root, cfg)} },
	}
	tasks = append(tasks, ttsTasks(ctx, deps, root, cfg.TTSProvider)...)
	tasks = append(tasks,
		func() []Check { return []Check{checkKokoro(ctx, deps, root, cfg.TTSProvider)} },
		func() []Check { return []Check{checkKokoroLocale(ctx, deps, root, cfg.TTSProvider, "en-GB")} },
		func() []Check { return []Check{checkKokoroLocale(ctx, deps, root, cfg.TTSProvider, "fr-FR")} },
		func() []Check { return checkLLMs(ctx, deps, cfg) },
		func() []Check { return []Check{checkPotProvider(ctx, deps, cfg)} },
		func() []Check { return []Check{checkDisk(deps, root, cfg)} },
		func() []Check { return []Check{checkTelegram(ctx, cfg)} },
		func() []Check { return checkRuntimeDirs(root) },
	)
	checks = append(checks, runGroups(maxDoctorWorkers, tasks)...)
	if deps.Installed && cfg.TTSProvider != "edge" {
		checks = installedVoices(checks)
	}
	return checks
}

func checkGPU(ctx context.Context, deps Deps, cfg config.Config) Check {
	switch cfg.HardwareDevice {
	case "cpu":
		return Check{
			Name:     "gpu",
			Status:   StatusSKIP,
			Detail:   "обрано CPU-режим (HARDWARE_DEVICE=cpu)",
			Required: false,
		}
	case "auto", "cuda", "mps":
	default:
		return Check{
			Name:     "gpu",
			Status:   StatusSKIP,
			Detail:   "пропущено через невалідний HARDWARE_DEVICE",
			Required: false,
		}
	}

	prof, err := toolchain.DetectHardware(ctx, cfg.HardwareDevice, toolchain.ProbeDeps{
		LookPath: deps.LookPath,
		Run:      deps.Run,
	})
	if err != nil {
		return Check{
			Name:     "gpu",
			Status:   StatusFAIL,
			Detail:   err.Error(),
			Required: true,
		}
	}
	if prof.Warning != "" {
		return Check{
			Name:     "gpu",
			Status:   StatusWARN,
			Detail:   prof.Warning,
			Required: false,
		}
	}
	if cfg.HardwareDevice == "cuda" {
		return Check{
			Name:     "gpu",
			Status:   StatusOK,
			Detail:   fmt.Sprintf("%s (ML=cuda, encoder=%s)", prof.GPUName, prof.VideoEncoder),
			Required: true,
		}
	}
	gpuLabel := prof.GPUName
	if gpuLabel == "" {
		gpuLabel = "CPU"
	}
	return Check{
		Name:     "gpu",
		Status:   StatusOK,
		Detail:   fmt.Sprintf("%s -> %s (ML=%s, encoder=%s)", cfg.HardwareDevice, gpuLabel, prof.EffectiveDevice, prof.VideoEncoder),
		Required: false,
	}
}

func checkDisk(deps Deps, root string, cfg config.Config) Check {
	if cfg.DiskMinFreeGB <= 0 {
		return Check{
			Name:     "disk",
			Status:   StatusSKIP,
			Detail:   "пропущено через невалідний DISK_MIN_FREE_GB",
			Required: true,
		}
	}
	free, err := deps.FreeBytes(root)
	if err != nil {
		return Check{
			Name:     "disk",
			Status:   StatusFAIL,
			Detail:   fmt.Sprintf("не вдалося перевірити вільне місце: %v", err),
			Required: true,
		}
	}
	const gib = uint64(1024 * 1024 * 1024)
	freeGB := float64(free) / float64(gib)
	if freeGB < float64(cfg.DiskMinFreeGB) {
		return Check{
			Name:     "disk",
			Status:   StatusFAIL,
			Detail:   fmt.Sprintf("%.1f GB вільно, потрібно мінімум %d GB", freeGB, cfg.DiskMinFreeGB),
			Required: true,
		}
	}
	return Check{
		Name:     "disk",
		Status:   StatusOK,
		Detail:   fmt.Sprintf("%.1f GB вільно (поріг %d GB)", freeGB, cfg.DiskMinFreeGB),
		Required: true,
	}
}

func checkRuntimeDirs(root string) []Check {
	var checks []Check
	for _, dir := range runtimeDirs {
		full := filepath.Join(root, dir)
		if err := os.MkdirAll(full, 0o755); err != nil {
			checks = append(checks, Check{
				Name:     "dir:" + dir,
				Status:   StatusFAIL,
				Detail:   fmt.Sprintf("не вдалося створити %s: %v", full, err),
				Required: true,
			})
			continue
		}
		probe, err := os.CreateTemp(full, ".doctor_probe-*")
		if err == nil {
			_, err = probe.WriteString("ok")
			err = errors.Join(err, probe.Close(), os.Remove(probe.Name()))
		}
		if err != nil {
			checks = append(checks, Check{
				Name:     "dir:" + dir,
				Status:   StatusFAIL,
				Detail:   fmt.Sprintf("немає прав запису в %s: %v", full, err),
				Required: true,
			})
			continue
		}

		checks = append(checks, Check{
			Name:     "dir:" + dir,
			Status:   StatusOK,
			Detail:   fmt.Sprintf("%s (доступно для запису)", full),
			Required: true,
		})
	}
	return checks
}

// LocalStatus is the low-latency subset used by Telegram.
func LocalStatus(deps Deps, root, path string) []Check {
	c, err := config.Load(path)
	if err != nil || len(c.Validate()) > 0 {
		return []Check{{Name: "config", Status: StatusFAIL}}
	}
	return append([]Check{checkDisk(deps, root, c)}, checkRuntimeDirs(root)...)
}
