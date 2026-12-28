package server

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"time"

	"farms/internal/config"
	"farms/internal/connect"
	"farms/internal/db"
	"farms/internal/llm"
	"farms/internal/programs"
)

// chooser finds the values of one field: the models of a server, the accounts of a key, the programs of this computer.
type chooser struct {
	field string
	ask   func(ctx context.Context, cfg config.Config) ([]connect.Option, connect.Result, map[string]string) // the map fills other fields
}

func (s *Server) chooser(module, field string) (chooser, bool) {
	if key := fieldOf(module, field); programs.Known(key) {
		return s.programsFor(key), true
	}
	switch module {
	case "bgutil:pot":
		return chooser{"YTDLP_POT_PROVIDER_URL", s.prober.Helper}, true
	case "llm":
		return chooser{"LLM_MODEL", func(ctx context.Context, cfg config.Config) ([]connect.Option, connect.Result, map[string]string) {
			options, got := s.prober.Models(ctx, cfg.PrimaryLLM())
			return options, got, nil
		}}, true
	case "llm:local":
		return chooser{"LOCAL_LLM_MODEL", func(ctx context.Context, cfg config.Config) ([]connect.Option, connect.Result, map[string]string) {
			ep := config.LLMEndpoint{Role: config.RoleLocal, Provider: config.ProviderLMStudio, BaseURL: cfg.LocalLLMBaseURL}
			if ep.BaseURL == "" {
				ep.BaseURL = config.DefaultLLMBaseURL(config.ProviderLMStudio)
			}
			options, got := s.prober.Models(ctx, ep)
			return options, got, nil
		}}, true
	case "meta:instagram":
		return chooser{"IG_USER_ID", s.prober.Accounts("instagram")}, true
	case "meta:threads":
		return chooser{"THREADS_USER_ID", s.prober.Accounts("threads")}, true
	}
	return chooser{}, false
}

// handleIntegrationsOptions lists what the owner may choose, with the values typed into the form and not saved yet.
// Nothing is stored and a stored key goes only to the address it was entered for.
func (s *Server) handleIntegrationsOptions(w http.ResponseWriter, r *http.Request) {
	var body saveRequest
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	protectSecrets(body.Values)
	find, ok := s.chooser(body.Check, body.Field)
	if !ok {
		writeErr(w, http.StatusBadRequest, errUnknownModule)
		return
	}
	now, next, _, err := s.candidate(body, integrationKeys[body.Check])
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if config.LLMRequiresAPIKey(next.LLMProvider) && body.Check == "llm" && next.LLMAPIKey == "" {
		writeErr(w, http.StatusBadRequest, errors.New("спершу вставте ключ"))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
	defer cancel()
	options, got, also := find.ask(ctx, next)
	if !got.Works() {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"error": got.Detail, "kind": got.Kind, "kept": connected(now, body.Check)})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"field": find.field, "options": options, "detail": got.Detail, "also": also})
}

// candidate returns the present settings and the same ones with the typed values, checked for the address of a stored key.
func (s *Server) candidate(body saveRequest, keys []string) (now, next config.Config, changes map[string]string, err error) {
	if now, err = s.loadConfig(); err != nil {
		return now, next, nil, errors.New("файл налаштувань не читається, перевірте його в «Компоненти і TTS»")
	}
	if err = now.VaultError(); err != nil {
		return now, next, nil, err
	}
	if changes, err = changesOf(now, body, keys); err != nil {
		return now, next, nil, err
	}
	if next, err = now.With(changes); err != nil {
		return now, next, nil, err
	}
	if key := needsNewKey(now, next, changes); key != "" {
		meta, _ := fieldMeta(key)
		return now, next, nil, errors.New("адреса сервісу змінюється, тому введіть «" + meta.Label + "» для неї")
	}
	return now, next, changes, nil
}

// pricedFor ties a typed price to the model in use, so a later model is never counted with it.
func pricedFor(cfg config.Config, changes map[string]string) {
	if slices.ContainsFunc([]string{"LLM_INPUT_USD_PER_MILLION", "LLM_OUTPUT_USD_PER_MILLION"}, func(key string) bool { _, ok := changes[key]; return ok }) {
		changes["LLM_PRICED_MODEL"] = cfg.LLMModel
	}
}

type spendingView struct {
	db.Spent
	Model    string `json:"model"`
	Paid     bool   `json:"paid"` // the main model is not on this computer
	Daily    int64  `json:"daily_limit"`
	Video    int64  `json:"video_limit"`
	Cap      *int64 `json:"cap_micro"` // nil: no limit in dollars
	Priced   bool   `json:"priced"`
	PricedAs string `json:"priced_as,omitempty"` // the price was entered for this other model
	Fallback bool   `json:"paid_fallback"`
	Trial    struct {
		Tokens int64  `json:"tokens"` // the most one trial can use
		Micro  *int64 `json:"micro"`  // nil: the price is unknown
	} `json:"trial"`
	Problem string `json:"problem,omitempty"`
}

func (s *Server) handleSpending(w http.ResponseWriter, r *http.Request) {
	cfg, err := s.loadConfig()
	if err != nil {
		writeErr(w, http.StatusConflict, err)
		return
	}
	limits, err := cfg.Spending()
	v := spendingView{Model: cfg.LLMModel, Paid: !cfg.LLMIsLocal(), Daily: limits.Daily, Video: limits.Video, Priced: limits.Priced, Fallback: cfg.PaidFallback()}
	if err != nil {
		v.Problem = err.Error()
	}
	if cfg.Value("LLM_MONTHLY_CAP_USD") != "" && err == nil {
		micro := int64(limits.Cap * 1e6)
		v.Cap = &micro
	}
	if !limits.Priced && limits.Input+limits.Output > 0 {
		v.PricedAs = cfg.Value("LLM_PRICED_MODEL")
	}
	v.Trial.Tokens = llm.TrialTokens
	if limits.Priced {
		micro := int64(float64(llm.TrialTokens) * max(limits.Input, limits.Output))
		v.Trial.Micro = &micro
	}
	if v.Spent, err = s.opts.Store.Spent(r.Context(), time.Now()); err != nil {
		writeErr(w, http.StatusInternalServerError, errors.New("не вдалося порахувати витрати"))
		return
	}
	writeJSON(w, http.StatusOK, v)
}
