package doctor

import (
	"context"
	"fmt"
	"strings"
	"time"

	"farms/internal/config"
)

const lmStudioHint = "запустіть LM Studio → Developer → Start Server і завантажте модель"

// checkLLMs probes the selected LLM_PROVIDER and, in LLM_ROUTING_MODE=hybrid, the local LM Studio
// too. A dead local server is only a WARN in hybrid mode: captions wait for it or, when the owner allows it, go to the cloud.
func checkLLMs(ctx context.Context, deps Deps, cfg config.Config) []Check {
	checks := []Check{checkLLM(ctx, deps, cfg)}
	if local, ok := cfg.LocalLLM(); ok {
		chk := checkLocalModels(ctx, deps, "llm:local", strings.TrimRight(local.BaseURL, "/")+"/models",
			local.Model, "", "Локальний LM Studio",
			lmStudioHint+"; "+withoutLocal(cfg))
		checks = append(checks, chk)
	}
	return checks
}

func withoutLocal(cfg config.Config) string {
	if cfg.PaidFallback() {
		return "поки він вимкнений, підписи пише платна модель (fallback дозволено)"
	}
	return "поки він вимкнений, підписи чекають: перехід на платну модель (fallback) не дозволено"
}

// checkLLM probes only the selected LLM_PROVIDER. No provider requires a running Ollama.
func checkLLM(ctx context.Context, deps Deps, cfg config.Config) Check {
	base := strings.TrimRight(cfg.LLMBaseURL, "/")
	switch cfg.LLMProvider {
	case config.ProviderGemini, config.ProviderOpenAI:
		return checkCloudLLM(ctx, deps, cfg, base)
	case config.ProviderLMStudio:
		return checkLocalModels(ctx, deps, "llm", base+"/models", cfg.LLMModel, cfg.LLMAPIKey, "LM Studio", lmStudioHint)
	case config.ProviderOllama:
		return checkLocalModels(ctx, deps, "llm", strings.TrimSuffix(base, "/v1")+"/api/tags", cfg.LLMModel, cfg.LLMAPIKey,
			"Ollama", "запустіть `ollama serve` (Ollama опціональна — можна обрати gemini або lmstudio)")
	default:
		return Check{Name: "llm", Status: StatusSKIP, Detail: "пропущено через невалідний LLM_PROVIDER"}
	}
}

func providerLabel(p string) string {
	if p == config.ProviderGemini {
		return "Google Gemini API"
	}
	return "OpenAI API"
}

// checkCloudLLM verifies the API key is present and accepted by GET {base}/models.
func checkCloudLLM(ctx context.Context, deps Deps, cfg config.Config, base string) Check {
	label := providerLabel(cfg.LLMProvider)
	if cfg.LLMAPIKey == "" {
		return Check{Name: "llm", Status: StatusFAIL, Required: true,
			Detail: fmt.Sprintf("LLM_PROVIDER=%s потребує LLM_API_KEY: додайте його в «Налаштування → Підключення»", cfg.LLMProvider)}
	}
	reqCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	code, err := deps.HTTPGetAuth(reqCtx, base+"/models", cfg.LLMAPIKey)
	switch {
	case err != nil:
		return Check{Name: "llm", Status: StatusWARN,
			Detail: fmt.Sprintf("%s недоступний (%s): перевірте інтернет/фаєрвол", label, firstLine(err.Error()))}
	case code == 400 || code == 401 || code == 403:
		return Check{Name: "llm", Status: StatusFAIL, Required: true,
			Detail: fmt.Sprintf("%s відхилив LLM_API_KEY (HTTP %d): перевірте ключ", label, code)}
	case code != 200:
		return Check{Name: "llm", Status: StatusWARN,
			Detail: fmt.Sprintf("%s відповів HTTP %d на %s/models", label, code, base)}
	}
	// A completion costs money, so Doctor never asks for one: the owner starts it from the card of the model.
	return Check{Name: "llm", Status: StatusOK,
		Detail: fmt.Sprintf("%s доступний, ключ прийнято; пробна генерація — у «Налаштування → Підключення» (провайдер=%s, модель=%s, хмара — без GPU_LOCK)",
			label, cfg.LLMProvider, cfg.LLMModel)}
}

// checkLocalModels verifies a local OpenAI-compatible server answers its model listing.
func checkLocalModels(ctx context.Context, deps Deps, name, url, model, key, label, hint string) Check {
	reqCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	code, err := deps.HTTPGetAuth(reqCtx, url, key)
	if err != nil || code != 200 {
		reason := fmt.Sprintf("HTTP %d", code)
		if err != nil {
			reason = firstLine(err.Error())
		}
		return Check{Name: name, Status: StatusWARN,
			Detail: fmt.Sprintf("%s недоступний на %s (%s): %s", label, url, reason, hint)}
	}
	return Check{Name: name, Status: StatusOK,
		Detail: fmt.Sprintf("%s доступний (%s, модель=%s, локально — з GPU_LOCK)", label, url, model)}
}
