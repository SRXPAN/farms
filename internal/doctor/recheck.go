package doctor

import (
	"context"
	"errors"
	"strings"

	"farms/internal/config"
	"farms/internal/toolchain"
)

// Recheck runs just the indicated integration with freshly loaded settings.
// In particular, changing an optional key never triggers a full TTS probe.
func Recheck(ctx context.Context, deps Deps, root string, cfg config.Config, name string) (Check, error) {
	layout := toolchain.Resolve(root)
	switch name {
	case "llm":
		return checkLLM(ctx, deps, cfg), nil
	case "disk":
		return checkDisk(deps, root, cfg), nil
	case "gpu":
		return checkGPU(ctx, deps, cfg), nil
	case "ctranslate2":
		return checkCTranslate2(ctx, deps, layout, cfg), nil
	case "adb", "scrcpy":
		android, _ := cfg.Android()
		if name == "adb" {
			return probeOptionalAndroidTool(ctx, deps, layout, name, android.ADBPath, "version"), nil
		}
		return probeOptionalAndroidTool(ctx, deps, layout, name, android.ScrcpyPath, "--version"), nil
	case "singbox":
		return checkSingBox(ctx, deps, layout, cfg), nil
	case "bgutil:pot":
		return checkPotProvider(ctx, deps, cfg), nil
	case "whisper:vulkan":
		return checkWhisperVulkan(root, cfg), nil
	case "telegram":
		return checkTelegram(ctx, cfg), nil
	case "tts:kokoro":
		return checkKokoro(ctx, deps, root, cfg.TTSProvider), nil
	case "tts:kokoro:en-GB", "tts:kokoro:fr-FR":
		return checkKokoroLocale(ctx, deps, root, cfg.TTSProvider, strings.TrimPrefix(name, "tts:kokoro:")), nil
	}
	for _, check := range growthChecks(cfg) {
		if check.Name == name {
			return check, nil
		}
	}
	return Check{}, errors.New("окрема перевірка цього модуля недоступна")
}
