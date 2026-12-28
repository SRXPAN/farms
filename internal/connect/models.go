package connect

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"farms/internal/config"
)

// Option is one value the owner can pick instead of typing it.
type Option struct {
	Value string `json:"value"`
	Label string `json:"label"`
	Note  string `json:"note,omitempty"`
}

// Families that answer with a picture, a sound or a vector: a script cannot be written with them.
var otherModels = []string{"embed", "whisper", "tts", "dall-e", "moderation", "realtime", "audio", "transcribe", "image", "imagen", "veo", "sora",
	"aqa", "rerank", "live", "lyria", "robotics", "computer-use"}

func writesText(id string) bool {
	id = strings.ToLower(id)
	return id != "" && !slices.ContainsFunc(otherModels, func(word string) bool { return strings.Contains(id, word) })
}

// Models asks the server which models it has. The list is free everywhere, no text is generated.
func (p Prober) Models(ctx context.Context, ep config.LLMEndpoint) ([]Option, Result) {
	base := strings.TrimRight(ep.BaseURL, "/")
	root := strings.TrimSuffix(base, "/v1")
	var out []Option
	switch ep.Provider {
	case config.ProviderLMStudio:
		out = p.lmStudio(ctx, root, ep.APIKey)
	case config.ProviderOllama:
		out = p.ollama(ctx, root, ep.APIKey)
	}
	if len(out) == 0 {
		got, ok := p.ask(ctx, "GET", base+"/models", bearer(ep.APIKey), nil)
		if answer := modelReply(serviceOf(ep), ep, got, ok); !answer.Works() {
			return nil, answer
		}
		var list struct {
			Data []struct {
				ID      string `json:"id"`
				Pricing struct {
					Prompt     string `json:"prompt"`
					Completion string `json:"completion"`
				} `json:"pricing"`
			} `json:"data"`
		}
		_ = json.Unmarshal(got.body, &list)
		for _, m := range list.Data {
			if id := strings.TrimPrefix(m.ID, "models/"); writesText(id) {
				out = append(out, Option{Value: id, Label: id, Note: perMillion(m.Pricing.Prompt, m.Pricing.Completion)})
			}
		}
	}
	if len(out) == 0 {
		return nil, Result{Kind: Setting, Detail: serviceOf(ep) + " відповідає, але моделей для тексту в ньому немає. Завантажте модель і повторіть"}
	}
	slices.SortFunc(out, func(a, b Option) int { return strings.Compare(a.Value, b.Value) })
	return out, Result{Kind: OK, Detail: "Знайдено моделей: " + strconv.Itoa(len(out))}
}

func serviceOf(ep config.LLMEndpoint) string {
	return map[string]string{config.ProviderGemini: "Google Gemini", config.ProviderOpenAI: "Сервер OpenAI", config.ProviderLMStudio: "LM Studio", config.ProviderOllama: "Ollama"}[ep.Provider]
}

// The list of LM Studio itself also tells what is in memory. Older versions do not have it.
func (p Prober) lmStudio(ctx context.Context, root, key string) []Option {
	got, ok := p.ask(ctx, "GET", root+"/api/v1/models", bearer(key), nil)
	var list struct {
		Models []struct {
			Type   string            `json:"type"`
			Key    string            `json:"key"`
			Name   string            `json:"display_name"`
			Loaded []json.RawMessage `json:"loaded_instances"`
		} `json:"models"`
	}
	if !ok || got.status != 200 || json.Unmarshal(got.body, &list) != nil {
		return nil
	}
	var out []Option
	for _, m := range list.Models {
		if m.Key == "" || m.Type != "" && m.Type != "llm" {
			continue
		}
		note := "на диску, запуститься з першим запитом"
		if len(m.Loaded) > 0 {
			note = "уже в пам’яті"
		}
		out = append(out, Option{Value: m.Key, Label: m.Key, Note: note})
	}
	return out
}

func (p Prober) ollama(ctx context.Context, root, key string) []Option {
	got, ok := p.ask(ctx, "GET", root+"/api/tags", bearer(key), nil)
	var list struct {
		Models []struct {
			Name   string `json:"name"`
			Remote string `json:"remote_host"`
			Size   int64  `json:"size"`
		} `json:"models"`
	}
	if !ok || got.status != 200 || json.Unmarshal(got.body, &list) != nil {
		return nil
	}
	var out []Option
	for _, m := range list.Models {
		if !writesText(m.Name) {
			continue
		}
		note := fmt.Sprintf("%.1f ГБ на цьому комп’ютері", float64(m.Size)/(1<<30))
		if m.Remote != "" || !(config.LLMEndpoint{Provider: config.ProviderOllama, BaseURL: root, Model: m.Name}).IsLocal() {
			note = "працює в хмарі Ollama, витрачає її ліміт"
		}
		out = append(out, Option{Value: m.Name, Label: m.Name, Note: note})
	}
	return out
}

// perMillion turns the price of one token, as OpenRouter and similar servers give it, into the units of the limits.
func perMillion(in, out string) string {
	a, err := strconv.ParseFloat(in, 64)
	b, err2 := strconv.ParseFloat(out, 64)
	if err != nil || err2 != nil || a < 0 || b < 0 {
		return ""
	}
	if a == 0 && b == 0 {
		return "без оплати"
	}
	return "$" + strconv.FormatFloat(a*1e6, 'f', -1, 64) + " / $" + strconv.FormatFloat(b*1e6, 'f', -1, 64) + " за млн токенів"
}

func modelReply(service string, ep config.LLMEndpoint, got reply, ok bool) Result {
	switch {
	case !ok && ep.IsLocal():
		return Result{Kind: Network, Detail: service + " не відповідає. Запустіть його сервер на цьому комп’ютері"}
	case !ok:
		return offline(service)
	case got.status == 400: // Gemini answers this way to a key of a wrong form
		return byStatus(service, 401)
	case got.status == 404:
		return Result{Kind: Setting, Detail: "За цією адресою немає сервера моделі"}
	case got.status != 200:
		return byStatus(service, got.status)
	}
	return Result{Kind: OK}
}
