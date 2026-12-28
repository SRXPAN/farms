package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"farms/internal/backup"
	"farms/internal/config"
	"farms/internal/connect"
	"farms/internal/db"
	"farms/internal/doctor"
	"farms/internal/events"
	"farms/internal/llm"
)

var errUnknownModule = errors.New("невідоме підключення")

// connectable lists the services an owner connects, each with the parameters without which it is off. One group is
// enough when there are several.
var connectable = map[string][][]string{
	"llm": {{"LLM_API_KEY"}}, "llm:local": {{"LOCAL_LLM_MODEL"}},
	"stocks:pexels": {{"PEXELS_API_KEY"}}, "stocks:pixabay": {{"PIXABAY_API_KEY"}}, "art:fal": {{falKey}}, alwaysOn: nil, "bgutil:pot": {{"YTDLP_POT_PROVIDER_URL"}},
	"research": {{"RESEARCH_PRIMARY"}, {"RESEARCH_NEWS"}, {"RESEARCH_DOMAINS"}, {"RESEARCH_CONTACT"}},
	"telegram": {{"TELEGRAM_BOT_TOKEN", "TELEGRAM_CHAT_ID"}}, "tracker": {{"TRACKER_ORIGIN", "TRACKER_PULL_TOKEN"}, {"TRACKER_API_URL", "TRACKER_API_TOKEN"}},
	"meta:instagram": {{"META_ACCESS_TOKEN", "IG_USER_ID"}}, "meta:threads": {{"THREADS_ACCESS_TOKEN", "THREADS_USER_ID"}, {"META_ACCESS_TOKEN", "THREADS_USER_ID"}},
	"healthchecks":  {{"HEALTHCHECKS_CYCLE_URL"}, {"HEALTHCHECKS_BACKUP_URL"}},
	backup.ToFolder: {{"BACKUP_COPY_DIR"}}, backup.ToCommand: {{"BACKUP_SYNC_CMD"}}, backup.ToRestic: {{"RESTIC_REPOSITORY", "RESTIC_PASSWORD_FILE"}},
}

// comfort holds the choices that stay when a service is disconnected and need no question to it.
var comfort = []string{"LLM_PROVIDER", "LLM_MODEL", "LLM_BASE_URL", "LOCAL_LLM_MODEL", "LOCAL_LLM_BASE_URL",
	"TELEGRAM_QUIET_MODE", "TELEGRAM_DIGEST_HOUR", "TELEGRAM_DIGEST_ENABLED", "TELEGRAM_DIGEST_TZ", "TELEGRAM_MUTED_EVENTS", "META_MEDIA_BASE_URL", "META_MEDIA_DIR", "RESTIC_PATH"}

// A stored key never goes to an address it was not entered for: the owner enters it again together with the new one.
var boundTo = map[string][]string{"LLM_API_KEY": {"LLM_PROVIDER", "LLM_BASE_URL"}, "TRACKER_PULL_TOKEN": {"TRACKER_ORIGIN"}}

type connectionView struct {
	On        bool         `json:"on"`
	Kind      connect.Kind `json:"kind,omitempty"` // the last answer of the service, "" when nobody has asked
	Account   string       `json:"account,omitempty"`
	Detail    string       `json:"detail,omitempty"`
	CheckedAt string       `json:"checked_at,omitempty"`
	WorkedAt  string       `json:"worked_at,omitempty"` // the last successful check
	Shared    bool         `json:"shared,omitempty"`    // the same key serves another connection
}

func (v connectionView) check(name string) doctor.Check {
	status := map[connect.Kind]doctor.Status{connect.OK: doctor.StatusOK, connect.Limit: doctor.StatusWARN, connect.Network: doctor.StatusWARN,
		connect.Setting: doctor.StatusWARN, connect.BadKey: doctor.StatusFAIL, connect.Denied: doctor.StatusFAIL}[v.Kind]
	return doctor.Check{Name: name, Status: status, Detail: v.Detail, Required: name == "llm"}
}

func stateKey(module string) string { return "connection:" + module }

func (s *Server) connection(ctx context.Context, cfg config.Config, module string) connectionView {
	var v connectionView
	if raw, ok, err := s.opts.Store.GetRuntimeState(ctx, stateKey(module)); err == nil && ok {
		_ = json.Unmarshal([]byte(raw), &v)
	}
	v.On, v.Shared = connected(cfg, module), false
	if !v.On {
		return connectionView{WorkedAt: v.WorkedAt}
	}
	v.Shared = metaKeyStays(cfg, module)
	return v
}

func connected(cfg config.Config, module string) bool {
	if name, ok := strings.CutPrefix(module, proxyModule); ok {
		return cfg.Value(name) != ""
	}
	switch module {
	case alwaysOn:
		return true
	case "llm":
		if !config.LLMRequiresAPIKey(cfg.LLMProvider) {
			return cfg.LLMProvider != ""
		}
	case "llm:local":
		_, on := cfg.LocalLLM()
		return on
	}
	return slices.ContainsFunc(connectable[module], func(group []string) bool {
		return !slices.ContainsFunc(group, func(key string) bool { return cfg.Value(key) == "" })
	})
}

func (s *Server) remember(ctx context.Context, module string, got connect.Result) {
	v := connectionView{Kind: got.Kind, Account: got.Account, Detail: got.Detail, CheckedAt: db.FormatTime(time.Now().UTC())}
	if got.Works() {
		v.WorkedAt = v.CheckedAt
	} else if raw, ok, err := s.opts.Store.GetRuntimeState(ctx, stateKey(module)); err == nil && ok {
		var old connectionView
		_ = json.Unmarshal([]byte(raw), &old)
		v.WorkedAt = old.WorkedAt
	}
	if raw, err := json.Marshal(v); err == nil {
		_ = s.opts.Store.SetRuntimeState(context.WithoutCancel(ctx), stateKey(module), string(raw), time.Now())
	}
}

// probe asks the service with the given settings, which may be only a candidate. Programs of this computer are started
// by Doctor instead.
func (s *Server) probe(ctx context.Context, cfg config.Config, module string) connect.Result {
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	if name, ok := strings.CutPrefix(module, proxyModule); ok {
		return s.probeProxy(ctx, cfg, name)
	}
	if strings.HasPrefix(module, "backup:") {
		return s.probeCopy(ctx, cfg, module)
	}
	if ask, ok := s.prober.Services()[module]; ok {
		got := ask(ctx, cfg)
		if module == "tracker" && got.Kind == connect.OK {
			brands, _ := s.opts.Store.ListBrands(ctx)
			for _, b := range brands {
				if b.OfferURL != "" {
					return s.prober.TrackerLink(ctx, cfg, b.ID, b.OfferURL)
				}
			}
		}
		return got
	}
	check, err := doctor.Recheck(ctx, doctor.DefaultDepsForRoot(s.opts.Root), s.opts.Root, cfg, module)
	if err != nil {
		return connect.Result{Kind: connect.Setting, Detail: err.Error()}
	}
	kind := connect.Setting
	if check.Status == doctor.StatusOK {
		kind = connect.OK
	}
	return connect.Result{Kind: kind, Detail: check.Detail}
}

func (s *Server) probeProxy(ctx context.Context, cfg config.Config, name string) connect.Result {
	raw, err := cfg.Proxy(name)
	if err != nil {
		return connect.Result{Kind: connect.Setting, Detail: "Адреса проксі має вигляд socks5://логін:пароль@адреса:порт"}
	}
	exit, err := probeExit(ctx, raw)
	if err != nil {
		return connect.Result{Kind: connect.Network, Detail: "Проксі не відповідає або не приймає логін і пароль"}
	}
	return connect.Result{Kind: connect.OK, Account: exit.IP, Detail: "Вихід через " + exit.IP + " · " + exit.Country}
}

func protectSecrets(values map[string]string) {
	for key, value := range values {
		if config.IsSecret(key) {
			events.Protect(value)
		}
	}
}

type saveRequest struct {
	Check  string            `json:"check"`
	Values map[string]string `json:"values"`
	Field  string            `json:"field"` // whose values to look for, see chooser
	Force  bool              `json:"force"` // keep the values although the service could not confirm them
}

func (s *Server) handleIntegrationsSave(w http.ResponseWriter, r *http.Request) {
	var body saveRequest
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	protectSecrets(body.Values) // before anything can fail with them
	keys, ok := moduleKeys(body.Check)
	if !ok {
		writeErr(w, http.StatusBadRequest, errUnknownModule)
		return
	}
	s.connectMu.Lock()
	defer s.connectMu.Unlock()
	now, next, changes, err := s.candidate(body, keys)
	if err == nil && len(changes) == 0 {
		err = errors.New("нових значень немає")
	}
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if err := newProblem(now, next); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if err := s.programProblem(r.Context(), next, changes); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	// The running clients keep the old key while the new one is being asked about.
	_, listed := connectable[body.Check]
	var got connect.Result
	asked := (listed && connected(next, body.Check) || strings.HasPrefix(body.Check, proxyModule)) && slices.ContainsFunc(sortedKeys(changes), func(key string) bool {
		return key != "LLM_PAID_FALLBACK" && (strings.HasPrefix(body.Check, "llm") || !slices.Contains(comfort, key))
	})
	if asked {
		got = s.probe(r.Context(), next, body.Check)
		if !got.Works() && (!body.Force || got.Kind != connect.Network && got.Kind != connect.Setting) {
			writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"error": got.Detail, "kind": got.Kind, "kept": connected(now, body.Check)})
			return
		}
	}
	if err := config.Save(s.opts.EnvPath, changes); err != nil {
		writeErr(w, http.StatusConflict, err)
		return
	}
	if asked {
		s.remember(r.Context(), body.Check, got)
	}
	s.applied(sortedKeys(changes))
	s.feed.add("info", "Підключення змінено: "+connectionName(body.Check))
	s.writeConnection(w, r, body.Check, keys)
}

func (s *Server) writeConnection(w http.ResponseWriter, r *http.Request, module string, keys []string) {
	cfg, err := s.loadConfig()
	if err != nil {
		writeErr(w, http.StatusConflict, err)
		return
	}
	view := s.connection(r.Context(), cfg, module)
	out := map[string]any{"ok": true, "check": module, "fields": buildIntegrationStates(cfg, keys), "connection": view, "vault": s.vaultView(cfg)}
	if view.Kind != "" {
		out["result"] = view.check(module)
	}
	writeJSON(w, http.StatusOK, out)
}

// handleIntegrationsCheck asks the service with the settings in force and remembers the answer.
func (s *Server) handleIntegrationsCheck(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Check string `json:"check"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	keys, ok := moduleKeys(body.Check)
	cfg, err := s.loadConfig()
	switch {
	case !ok:
		writeErr(w, http.StatusBadRequest, errUnknownModule)
		return
	case err != nil:
		writeErr(w, http.StatusConflict, err)
		return
	case cfg.VaultError() != nil:
		writeErr(w, http.StatusConflict, cfg.VaultError())
		return
	case !connected(cfg, body.Check):
		writeErr(w, http.StatusConflict, errors.New("спершу підключіть сервіс"))
		return
	}
	s.remember(r.Context(), body.Check, s.probe(r.Context(), cfg, body.Check))
	if body.Check == "telegram" {
		s.bot.Refresh() // the reader may be waiting for another program to let the bot go
	}
	s.writeConnection(w, r, body.Check, keys)
}

// handleIntegrationsDisconnect erases the keys of one service. Running work stops asking it with its next request.
func (s *Server) handleIntegrationsDisconnect(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Check string `json:"check"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	keys, ok := moduleKeys(body.Check)
	_, listed := connectable[body.Check]
	if !ok || body.Check == alwaysOn || !listed && !strings.HasPrefix(body.Check, proxyModule) {
		writeErr(w, http.StatusBadRequest, errUnknownModule)
		return
	}
	s.connectMu.Lock()
	defer s.connectMu.Unlock()
	cfg, err := s.loadConfig()
	if err != nil {
		writeErr(w, http.StatusConflict, err)
		return
	}
	changes := map[string]string{}
	for _, key := range slices.Concat(keys, slices.Concat(connectable[body.Check]...)) {
		if !slices.Contains(comfort, key) && cfg.Value(key) != "" {
			changes[key] = ""
		}
	}
	if body.Check == "llm:local" {
		changes = map[string]string{"LLM_ROUTING_MODE": config.RoutingSingle}
	}
	if metaKeyStays(cfg, body.Check) {
		delete(changes, "META_ACCESS_TOKEN") // the other platform still works with it
	}
	if err := config.Save(s.opts.EnvPath, changes); err != nil {
		writeErr(w, http.StatusConflict, err)
		return
	}
	_ = s.opts.Store.SetRuntimeState(context.WithoutCancel(r.Context()), stateKey(body.Check), "{}", time.Now())
	if body.Check == "telegram" {
		s.forgetTelegram(r.Context())
	}
	s.applied(sortedKeys(changes))
	s.feed.add("info", "Від’єднано: "+connectionName(body.Check))
	s.writeConnection(w, r, body.Check, keys)
}

// applied lets the parts that hold a connection open take the new settings. All the others read them before every request.
func (s *Server) applied(keys []string) {
	has := func(prefix string) bool {
		return slices.ContainsFunc(keys, func(key string) bool { return strings.HasPrefix(key, prefix) })
	}
	if has("TELEGRAM_BOT_TOKEN") || has("TELEGRAM_CHAT_ID") { // the rest is read before every message
		s.bot.Refresh()
	}
	if cfg, err := s.loadConfig(); err == nil && has("LLM_") {
		_ = llm.ResetCircuit(context.Background(), s.opts.Store, cfg, time.Now())
	}
	s.accountChanged(context.Background(), keys)
	if has("PROXY_") || has("SINGBOX_") {
		s.reloadGateway()
	}
}
