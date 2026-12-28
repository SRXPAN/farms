package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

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
	"stocks:pexels": {{"PEXELS_API_KEY"}}, "stocks:pixabay": {{"PIXABAY_API_KEY"}}, "bgutil:pot": {{"YTDLP_POT_PROVIDER_URL"}},
	"research": {{"RESEARCH_PRIMARY"}, {"RESEARCH_NEWS"}, {"RESEARCH_DOMAINS"}, {"RESEARCH_CONTACT"}},
	"telegram": {{"TELEGRAM_BOT_TOKEN", "TELEGRAM_CHAT_ID"}}, "tracker": {{"TRACKER_ORIGIN", "TRACKER_PULL_TOKEN"}, {"TRACKER_API_URL", "TRACKER_API_TOKEN"}},
	"meta:instagram": {{"META_ACCESS_TOKEN", "IG_USER_ID"}}, "meta:threads": {{"META_ACCESS_TOKEN", "THREADS_USER_ID"}},
	"healthchecks": {{"HEALTHCHECKS_CYCLE_URL"}, {"HEALTHCHECKS_BACKUP_URL"}},
	"backup:sync":  {{"BACKUP_SYNC_CMD"}}, "backup:restic": {{"RESTIC_REPOSITORY", "RESTIC_PASSWORD_FILE"}},
}

// comfort holds the choices that stay when a service is disconnected and need no question to it.
var comfort = []string{"LLM_PROVIDER", "LLM_MODEL", "LLM_BASE_URL", "LOCAL_LLM_MODEL", "LOCAL_LLM_BASE_URL",
	"TELEGRAM_QUIET_MODE", "TELEGRAM_DIGEST_HOUR", "META_MEDIA_BASE_URL"}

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
	if strings.HasPrefix(module, "meta:") {
		v.Shared = connected(cfg, "meta:instagram") && connected(cfg, "meta:threads")
	}
	return v
}

func connected(cfg config.Config, module string) bool {
	if name, ok := strings.CutPrefix(module, proxyModule); ok {
		return cfg.Value(name) != ""
	}
	switch module {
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
	if ask, ok := s.prober.Services()[module]; ok {
		return ask(ctx, cfg)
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

type saveRequest struct {
	Check  string            `json:"check"`
	Values map[string]string `json:"values"`
	Force  bool              `json:"force"` // keep the values although the service could not confirm them
}

// changesOf leaves only what differs from the present settings. An empty secret means "keep", never "erase".
func changesOf(cfg config.Config, body saveRequest, keys []string) (map[string]string, error) {
	out := map[string]string{}
	for key, value := range body.Values {
		meta, known := fieldMeta(key)
		if !known || !slices.Contains(keys, key) {
			return nil, errors.New("це підключення не має такого поля")
		}
		value = strings.TrimSpace(value)
		if strings.ContainsAny(value, "\r\n\t\x00") || len(value) > 1024 || meta.Secret && key != "BACKUP_SYNC_CMD" && strings.ContainsAny(value, "\"'") {
			return nil, errors.New("«" + meta.Label + "»: зайві символи у значенні")
		}
		if meta.Choices != nil && value != "" && !slices.ContainsFunc(meta.Choices, func(c fieldChoice) bool { return c.Value == value }) {
			return nil, errors.New("«" + meta.Label + "»: оберіть значення зі списку")
		}
		if meta.Secret && value == "" || value == cfg.Value(key) {
			continue
		}
		if config.FixedByProcess(key) {
			return nil, errors.New("«" + meta.Label + "»: " + config.ErrFixedByProcess.Error())
		}
		out[key] = value
	}
	if provider, ok := out["LLM_PROVIDER"]; ok && out["LLM_BASE_URL"] == "" && cfg.LLMProvider != provider {
		out["LLM_BASE_URL"] = "" // the address of the previous service
	}
	return out, nil
}

// needsNewKey reports a change that would send a stored key to another address.
func needsNewKey(now, next config.Config, changes map[string]string) string {
	for key, places := range boundTo {
		if _, entered := changes[key]; entered || now.Value(key) == "" || key == "LLM_API_KEY" && next.PrimaryLLM().IsLocal() {
			continue
		}
		if slices.ContainsFunc(places, func(place string) bool { return hostOf(now.Value(place)) != hostOf(next.Value(place)) }) {
			return key
		}
	}
	return ""
}

func hostOf(value string) string {
	if u, err := url.Parse(value); err == nil && u.Host != "" {
		return u.Scheme + "://" + u.Host
	}
	return value
}

// newProblem returns the first complaint about the candidate that the present settings do not have.
func newProblem(now, next config.Config) error {
	known := map[string]bool{}
	for _, err := range now.Validate() {
		known[err.Error()] = true
	}
	for _, err := range next.Validate() {
		if !known[err.Error()] {
			return inWords(err)
		}
	}
	if _, err := next.Digest(); err != nil {
		return inWords(err)
	}
	return nil
}

func (s *Server) handleIntegrationsSave(w http.ResponseWriter, r *http.Request) {
	var body saveRequest
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	for key, value := range body.Values {
		if config.IsSecret(key) {
			events.Protect(value) // before anything can fail with it
		}
	}
	keys, ok := moduleKeys(body.Check)
	if !ok {
		writeErr(w, http.StatusBadRequest, errUnknownModule)
		return
	}
	s.connectMu.Lock()
	defer s.connectMu.Unlock()
	now, err := s.loadConfig()
	if err != nil {
		writeErr(w, http.StatusConflict, errors.New("файл налаштувань не читається, перевірте його в «Компоненти і TTS»"))
		return
	}
	if err := now.VaultError(); err != nil {
		writeErr(w, http.StatusConflict, err)
		return
	}
	changes, err := changesOf(now, body, keys)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if len(changes) == 0 {
		writeErr(w, http.StatusBadRequest, errors.New("нових значень немає"))
		return
	}
	next, err := now.With(changes)
	if err != nil {
		writeErr(w, http.StatusConflict, err)
		return
	}
	if key := needsNewKey(now, next, changes); key != "" {
		meta, _ := fieldMeta(key)
		writeErr(w, http.StatusBadRequest, errors.New("адреса сервісу змінюється, тому введіть «"+meta.Label+"» для неї"))
		return
	}
	if err := newProblem(now, next); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	// The running clients keep the old key while the new one is being asked about.
	_, listed := connectable[body.Check]
	var got connect.Result
	asked := (listed && connected(next, body.Check) || strings.HasPrefix(body.Check, proxyModule)) &&
		(strings.HasPrefix(body.Check, "llm") || slices.ContainsFunc(sortedKeys(changes), func(key string) bool { return !slices.Contains(comfort, key) }))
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
	if !ok || !listed && !strings.HasPrefix(body.Check, proxyModule) {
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
	if s.connection(r.Context(), cfg, body.Check).Shared {
		delete(changes, "META_ACCESS_TOKEN") // the other platform still works with it
	}
	if err := config.Save(s.opts.EnvPath, changes); err != nil {
		writeErr(w, http.StatusConflict, err)
		return
	}
	_ = s.opts.Store.SetRuntimeState(context.WithoutCancel(r.Context()), stateKey(body.Check), "{}", time.Now())
	s.applied(sortedKeys(changes))
	s.feed.add("info", "Від’єднано: "+connectionName(body.Check))
	s.writeConnection(w, r, body.Check, keys)
}

// applied lets the parts that hold a connection open take the new settings. All the others read them before every request.
func (s *Server) applied(keys []string) {
	has := func(prefix string) bool {
		return slices.ContainsFunc(keys, func(key string) bool { return strings.HasPrefix(key, prefix) })
	}
	if has("TELEGRAM_") {
		s.bot.Refresh()
	}
	if cfg, err := s.loadConfig(); err == nil && has("LLM_") {
		_ = llm.ResetCircuit(context.Background(), s.opts.Store, cfg, time.Now())
	}
	if has("PROXY_") || has("SINGBOX_") {
		s.reloadGateway()
	}
}
