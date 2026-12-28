package doctor

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"

	"farms/internal/config"
)

const lmStudioHint = "запустіть LM Studio → Developer → Start Server і завантажте модель"

// checkLLMs probes the selected LLM_PROVIDER and, in LLM_ROUTING_MODE=hybrid, the local LM Studio
// too. A dead local server is only a WARN in hybrid mode: routine tasks fall back to the cloud.
func checkLLMs(ctx context.Context, deps Deps, cfg config.Config) []Check {
	checks := []Check{checkLLM(ctx, deps, cfg)}
	if local, ok := cfg.LocalLLM(); ok {
		chk := checkLocalModels(ctx, deps, "llm:local", strings.TrimRight(local.BaseURL, "/")+"/models",
			local.Model, "", "Локальний LM Studio",
			lmStudioHint+"; поки він вимкнений, caption іде в хмару (fallback)")
		checks = append(checks, chk)
	}
	return checks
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
	if chk, failed := probeCloudModel(ctx, deps, cfg, base, label); failed {
		return chk
	}
	return Check{Name: "llm", Status: StatusOK,
		Detail: fmt.Sprintf("%s доступний, ключ прийнято, модель відповідає (провайдер=%s, модель=%s, хмара — без GPU_LOCK)",
			label, cfg.LLMProvider, cfg.LLMModel)}
}

var apiMessageRe = regexp.MustCompile(`"message"\s*:\s*"([^"]{1,300})"`)

// probeCloudModel sends a tiny real completion: GET /models still lists models that already answer
// HTTP 404 "no longer available to new users", so only a real call proves LLM_MODEL works.
// failed=false means OK or probe skipped (no HTTPPostJSON in mocked deps).
func probeCloudModel(ctx context.Context, deps Deps, cfg config.Config, base, label string) (Check, bool) {
	if deps.HTTPPostJSON == nil {
		return Check{}, false
	}
	payload, _ := json.Marshal(map[string]any{
		"model":      cfg.LLMModel,
		"messages":   []map[string]string{{"role": "user", "content": "ping"}},
		"max_tokens": 8,
	})
	reqCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	code, body, err := deps.HTTPPostJSON(reqCtx, base+"/chat/completions", cfg.LLMAPIKey, payload)
	reason := fmt.Sprintf("HTTP %d", code)
	if m := apiMessageRe.FindSubmatch(body); m != nil {
		reason += ": " + string(m[1])
	}
	switch {
	case err != nil:
		return Check{Name: "llm", Status: StatusWARN,
			Detail: fmt.Sprintf("%s: ключ прийнято, але тестовий запит до %s не вдався (%s)", label, cfg.LLMModel, firstLine(err.Error()))}, true
	case code == 404:
		return Check{Name: "llm", Status: StatusFAIL, Required: true,
			Detail: fmt.Sprintf("%s: модель LLM_MODEL=%s недоступна (%s) — змініть LLM_MODEL у «Налаштування → Підключення»", label, cfg.LLMModel, reason)}, true
	case code == 401 || code == 403:
		return Check{Name: "llm", Status: StatusFAIL, Required: true,
			Detail: fmt.Sprintf("%s: немає доступу до моделі %s (%s)", label, cfg.LLMModel, reason)}, true
	case code >= 400:
		return Check{Name: "llm", Status: StatusWARN,
			Detail: fmt.Sprintf("%s: тестовий запит до %s повернув %s", label, cfg.LLMModel, reason)}, true
	}
	return Check{}, false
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
