package doctor

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"farms/internal/config"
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
			Check{Name: "llm", Status: StatusSKIP, Detail: "пропущено: відсутній або невалідний .env", Required: false},
			Check{Name: "disk", Status: StatusSKIP, Detail: "пропущено: відсутній або невалідний .env", Required: true},
		)
		checks = append(checks, checkRuntimeDirs(root)...)
		return checks
	}

	checks = append(checks, Check{
		Name:     ".env",
		Status:   StatusOK,
		Detail:   envPath,
		Required: true,
	})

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

	checks = append(checks, checkGPU(ctx, deps, cfg))
	checks = append(checks, checkLLM(ctx, deps, cfg))
	checks = append(checks, checkDisk(deps, root, cfg))
	checks = append(checks, checkRuntimeDirs(root)...)
	return checks
}

func checkGPU(ctx context.Context, deps Deps, cfg config.Config) Check {
	switch cfg.HardwareDevice {
	case "cuda":
		if _, err := deps.LookPath("nvidia-smi"); err != nil {
			return Check{
				Name:     "gpu",
				Status:   StatusFAIL,
				Detail:   "HARDWARE_DEVICE=cuda, але nvidia-smi не знайдено в PATH",
				Required: true,
			}
		}
		runCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		out, err := deps.Run(runCtx, "nvidia-smi", "--query-gpu=name,memory.total,driver_version", "--format=csv,noheader")
		if err != nil {
			return Check{
				Name:     "gpu",
				Status:   StatusFAIL,
				Detail:   fmt.Sprintf("помилка nvidia-smi: %s", formatRunErr(err, out)),
				Required: true,
			}
		}
		line := firstLine(out)
		if msg, bad := checkBlackwellDriver(line); bad {
			return Check{
				Name:     "gpu",
				Status:   StatusFAIL,
				Detail:   fmt.Sprintf("%s — %s", line, msg),
				Required: true,
			}
		}
		return Check{
			Name:     "gpu",
			Status:   StatusOK,
			Detail:   line,
			Required: true,
		}
	case "mps":
		return Check{
			Name:     "gpu",
			Status:   StatusWARN,
			Detail:   "HARDWARE_DEVICE=mps доступний лише на macOS Apple Silicon",
			Required: false,
		}
	case "cpu":
		return Check{
			Name:     "gpu",
			Status:   StatusSKIP,
			Detail:   "обрано CPU-режим (HARDWARE_DEVICE=cpu)",
			Required: false,
		}
	default:
		return Check{
			Name:     "gpu",
			Status:   StatusSKIP,
			Detail:   "пропущено через невалідний HARDWARE_DEVICE",
			Required: false,
		}
	}
}

func checkBlackwellDriver(csvLine string) (string, bool) {
	parts := strings.Split(csvLine, ",")
	if len(parts) < 3 {
		return "", false
	}
	gpuName := strings.ToUpper(strings.TrimSpace(parts[0]))
	isBlackwell := strings.Contains(gpuName, "RTX 50") || strings.Contains(gpuName, "BLACKWELL")
	if !isBlackwell {
		return "", false
	}
	drv := strings.TrimSpace(parts[2])
	majorStr, _, _ := strings.Cut(drv, ".")
	major, err := strconv.Atoi(majorStr)
	if err != nil {
		return "", false
	}
	if major < 570 {
		return fmt.Sprintf("для Blackwell (sm_120 / CUDA 12.8) потрібен драйвер NVIDIA >= 570, встановлено %s", drv), true
	}
	return "", false
}

func checkLLM(ctx context.Context, deps Deps, cfg config.Config) Check {
	switch cfg.LLMProvider {
	case "ollama":
		base := strings.TrimRight(cfg.LLMBaseURL, "/")
		base = strings.TrimSuffix(base, "/v1")
		if base == "" {
			return Check{
				Name:     "llm",
				Status:   StatusWARN,
				Detail:   "некоректний LLM_BASE_URL для перевірки Ollama",
				Required: false,
			}
		}
		reqCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
		tagsURL := base + "/api/tags"
		code, err := deps.HTTPGet(reqCtx, tagsURL)
		if err != nil || code != 200 {
			reason := fmt.Sprintf("HTTP %d", code)
			if err != nil {
				reason = err.Error()
			}
			return Check{
				Name:     "llm",
				Status:   StatusWARN,
				Detail:   fmt.Sprintf("Ollama недоступна на %s (%s) — знадобиться з Фази 2", tagsURL, reason),
				Required: false,
			}
		}
		return Check{
			Name:     "llm",
			Status:   StatusOK,
			Detail:   fmt.Sprintf("Ollama доступна (%s, модель=%s)", tagsURL, cfg.LLMModel),
			Required: false,
		}
	case "openai":
		if cfg.LLMAPIKey == "" {
			return Check{
				Name:     "llm",
				Status:   StatusFAIL,
				Detail:   "LLM_PROVIDER=openai потребує непорожнього LLM_API_KEY",
				Required: true,
			}
		}
		return Check{
			Name:     "llm",
			Status:   StatusOK,
			Detail:   fmt.Sprintf("OpenAI API налаштовано (модель=%s)", cfg.LLMModel),
			Required: false,
		}
	default:
		return Check{
			Name:     "llm",
			Status:   StatusSKIP,
			Detail:   "пропущено через невалідний LLM_PROVIDER",
			Required: false,
		}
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
	minBytes := uint64(cfg.DiskMinFreeGB) * gib
	if free < minBytes {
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
		probe := filepath.Join(full, ".doctor_probe")
		if err := os.WriteFile(probe, []byte("ok"), 0o600); err != nil {
			checks = append(checks, Check{
				Name:     "dir:" + dir,
				Status:   StatusFAIL,
				Detail:   fmt.Sprintf("немає прав запису в %s: %v", full, err),
				Required: true,
			})
			continue
		}
		_ = os.Remove(probe)
		checks = append(checks, Check{
			Name:     "dir:" + dir,
			Status:   StatusOK,
			Detail:   fmt.Sprintf("%s (доступно для запису)", full),
			Required: true,
		})
	}
	return checks
}
