package doctor

import (
	"context"
	"fmt"
	"strings"
	"time"

	"farms/internal/config"
	"farms/internal/toolchain"
)

func checkCTranslate2(ctx context.Context, deps Deps, layout toolchain.Layout, cfg config.Config) Check {
	switch cfg.HardwareDevice {
	case "cpu":
		return Check{
			Name:     "ctranslate2",
			Status:   StatusOK,
			Detail:   ct2CPUDetail(layout, "обрано cpu/int8"),
			Required: false,
		}
	case "auto", "cuda", "mps":
	default:
		return Check{
			Name:     "ctranslate2",
			Status:   StatusSKIP,
			Detail:   "пропущено через невалідний HARDWARE_DEVICE",
			Required: false,
		}
	}

	prof, err := toolchain.DetectHardware(ctx, cfg.HardwareDevice, toolchain.ProbeDeps{
		LookPath: deps.LookPath,
		Run:      deps.Run,
	})
	if err != nil || prof.EffectiveDevice == "cpu" || prof.EffectiveDevice == "mps" {
		return Check{
			Name:     "ctranslate2",
			Status:   StatusOK,
			Detail:   ct2CPUDetail(layout, "cpu/int8 режим"),
			Required: false,
		}
	}

	runCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	out, runErr := deps.Run(
		runCtx,
		"uv",
		"run",
		"--no-project",
		"--python",
		"3.11",
		"--with",
		"ctranslate2",
		"python",
		"-c",
		"import ctranslate2; print('CT2_CUDA=' + str(ctranslate2.get_cuda_device_count()))",
	)
	line := firstLine(out)
	if runErr != nil || !strings.Contains(line, "CT2_CUDA=") || strings.Contains(line, "CT2_CUDA=0") {
		return Check{
			Name:     "ctranslate2",
			Status:   StatusWARN,
			Detail:   "CTranslate2 CUDA smoke-test не пройдено — faster-whisper автоматично перемкнеться на cpu/int8",
			Required: false,
		}
	}

	return Check{
		Name:     "ctranslate2",
		Status:   StatusOK,
		Detail:   ct2CPUDetail(layout, fmt.Sprintf("CUDA готовий (%s)", line)),
		Required: false,
	}
}

func ct2CPUDetail(layout toolchain.Layout, prefix string) string {
	if layout.ModelsDir != "" {
		return fmt.Sprintf("CTranslate2 %s (локальні моделі в %s)", prefix, layout.ModelsDir)
	}
	return fmt.Sprintf("CTranslate2 %s", prefix)
}
