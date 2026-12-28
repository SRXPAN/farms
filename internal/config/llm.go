package config

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"
)

// LLM providers. All of them are reached through the OpenAI-compatible /chat/completions API;
// Ollama is optional and no longer required by any phase.
const (
	ProviderGemini   = "gemini"
	ProviderLMStudio = "lmstudio"
	ProviderOpenAI   = "openai"
	ProviderOllama   = "ollama"
)

// LLM routing modes: single sends every task to LLM_PROVIDER; hybrid sends routine text tasks to
// the local LM Studio (LOCAL_LLM_*) and complex ones to the cloud provider, with mutual fallback.
const (
	RoutingSingle = "single"
	RoutingHybrid = "hybrid"
)

// Endpoint roles used in logs, doctor and the Workbench.
const (
	RolePrimary = "primary"
	RoleLocal   = "local"
)

// LLMProviders lists the accepted LLM_PROVIDER values in display order.
var LLMProviders = []string{ProviderGemini, ProviderLMStudio, ProviderOpenAI, ProviderOllama}

var llmDefaultBaseURL = map[string]string{
	ProviderGemini:   "https://generativelanguage.googleapis.com/v1beta/openai/",
	ProviderLMStudio: "http://localhost:1234/v1",
	ProviderOpenAI:   "https://api.openai.com/v1",
	ProviderOllama:   "http://localhost:11434/v1",
}

// LLMEndpoint is one resolved OpenAI-compatible backend.
type LLMEndpoint struct {
	Role     string
	Provider string
	BaseURL  string
	APIKey   string
	Model    string
}

// IsLocal reports whether the endpoint is a model on this machine (loopback host). Local models share
// the GPU with ML adapters and must take GPU_LOCK; cloud providers never do.
func (e LLMEndpoint) IsLocal() bool {
	if e.Provider == ProviderGemini || e.runsElsewhere() {
		return false
	}
	u, err := url.Parse(e.BaseURL)
	if err != nil {
		return false
	}
	host := strings.ToLower(u.Hostname())
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// SupportsJSONMode reports whether response_format={"type":"json_object"} is accepted.
// LM Studio only accepts json_schema/text, so JSON is enforced by the prompt and the parser instead.
func (e LLMEndpoint) SupportsJSONMode() bool {
	return e.Provider != ProviderLMStudio
}

// DefaultLLMBaseURL returns the endpoint used when LLM_BASE_URL is empty ("" for unknown providers).
func DefaultLLMBaseURL(provider string) string {
	return llmDefaultBaseURL[provider]
}

// LLMRequiresAPIKey reports whether provider cannot work without LLM_API_KEY.
func LLMRequiresAPIKey(provider string) bool {
	return provider == ProviderGemini || provider == ProviderOpenAI
}

// PrimaryLLM is the LLM_PROVIDER endpoint (the cloud model in hybrid mode).
func (c Config) PrimaryLLM() LLMEndpoint {
	return LLMEndpoint{Role: RolePrimary, Provider: c.LLMProvider, BaseURL: c.LLMBaseURL, APIKey: c.LLMAPIKey, Model: c.LLMModel}
}

// LocalLLM returns the LM Studio endpoint; ok is false unless LLM_ROUTING_MODE=hybrid.
func (c Config) LocalLLM() (LLMEndpoint, bool) {
	if c.LLMRoutingMode != RoutingHybrid {
		return LLMEndpoint{}, false
	}
	return LLMEndpoint{Role: RoleLocal, Provider: ProviderLMStudio, BaseURL: c.LocalLLMBaseURL, Model: c.LocalLLMModel}, true
}

// LLMIsLocal reports whether the primary endpoint is a local model.
func (c Config) LLMIsLocal() bool { return c.PrimaryLLM().IsLocal() }

// LLMSupportsJSONMode reports whether the primary endpoint accepts JSON mode.
func (c Config) LLMSupportsJSONMode() bool { return c.PrimaryLLM().SupportsJSONMode() }

// loadLLMRouting reads the optional hybrid-routing keys (defaults keep single mode).
func (c *Config) loadLLMRouting(values map[string]string) {
	c.LLMRoutingMode = strings.ToLower(strings.TrimSpace(values["LLM_ROUTING_MODE"]))
	if c.LLMRoutingMode == "" {
		c.LLMRoutingMode = RoutingSingle
	}
	c.LocalLLMBaseURL = strings.TrimSpace(values["LOCAL_LLM_BASE_URL"])
	c.LocalLLMModel = strings.TrimSpace(values["LOCAL_LLM_MODEL"])
	if c.LocalLLMBaseURL == "" && c.LLMRoutingMode == RoutingHybrid {
		c.LocalLLMBaseURL = DefaultLLMBaseURL(ProviderLMStudio)
	}
}

func (c Config) redactedLLM(m map[string]string) {
	m["LLM_ROUTING_MODE"] = c.LLMRoutingMode
	m["LOCAL_LLM_BASE_URL"] = c.LocalLLMBaseURL
	m["LOCAL_LLM_MODEL"] = c.LocalLLMModel
}

func (c Config) validateLLM() []error {
	var errs []error
	if _, ok := llmDefaultBaseURL[c.LLMProvider]; !ok {
		errs = append(errs, fmt.Errorf("LLM_PROVIDER має бути одним із [%s], отримано %q",
			strings.Join(LLMProviders, ", "), c.LLMProvider))
	}
	if LLMRequiresAPIKey(c.LLMProvider) && c.LLMAPIKey == "" {
		errs = append(errs, fmt.Errorf("LLM_API_KEY обов'язковий, коли LLM_PROVIDER=%s", c.LLMProvider))
	}
	if err := validateHTTPURL(c.LLMBaseURL); err != nil {
		errs = append(errs, fmt.Errorf("LLM_BASE_URL: %w", err))
	}
	if strings.TrimSpace(c.LLMModel) == "" {
		errs = append(errs, errors.New("LLM_MODEL не може бути порожнім"))
	}
	return append(errs, c.validateRouting()...)
}

func (c Config) validateRouting() []error {
	switch c.LLMRoutingMode {
	case "", RoutingSingle:
		return nil
	case RoutingHybrid:
	default:
		return []error{fmt.Errorf("LLM_ROUTING_MODE має бути single або hybrid, отримано %q", c.LLMRoutingMode)}
	}
	var errs []error
	if c.PrimaryLLM().IsLocal() {
		errs = append(errs, errors.New("у режимі hybrid LLM_PROVIDER має бути хмарним (gemini/openai), локальна модель задається через LOCAL_LLM_*"))
	}
	if err := validateHTTPURL(c.LocalLLMBaseURL); err != nil {
		errs = append(errs, fmt.Errorf("LOCAL_LLM_BASE_URL: %w", err))
	}
	if c.LocalLLMModel == "" {
		errs = append(errs, errors.New("LOCAL_LLM_MODEL обов'язковий у режимі hybrid (напр. qwen/qwen3.5-9b)"))
	}
	return errs
}
