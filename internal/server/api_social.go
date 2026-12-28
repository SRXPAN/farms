package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"farms/internal/config"
	"farms/internal/connect"
	"farms/internal/db"
	"farms/internal/events"
	"farms/internal/meta"
	"farms/internal/publisher"
)

var metaPlatforms = []string{"instagram", "threads"}

// metaKeyStays tells whether the common key of Meta still serves the other platform after this one is disconnected.
func metaKeyStays(cfg config.Config, module string) bool {
	threads, _ := meta.For(cfg, "threads")
	switch module {
	case "meta:instagram":
		return connected(cfg, "meta:threads") && threads.TokenKey == "META_ACCESS_TOKEN"
	case "meta:threads":
		return connected(cfg, "meta:instagram")
	}
	return false
}

// keyLife is what the farm knows about the term of a key. The platforms name the term only when they prolong it.
type keyLife struct {
	Since   string `json:"since,omitempty"`   // when the farm got the key
	Until   string `json:"until,omitempty"`   // the term named by the platform
	Trouble string `json:"trouble,omitempty"` // why the last renewal failed
	Tried   string `json:"tried,omitempty"`
}

func (s *Server) keyLife(ctx context.Context, platform string) (life keyLife) {
	if raw, ok, err := s.opts.Store.GetRuntimeState(ctx, "meta:key:"+platform); err == nil && ok {
		_ = json.Unmarshal([]byte(raw), &life)
	}
	return life
}

func (s *Server) saveKeyLife(ctx context.Context, platform string, life keyLife) {
	if raw, err := json.Marshal(life); err == nil {
		_ = s.opts.Store.SetRuntimeState(context.WithoutCancel(ctx), "meta:key:"+platform, string(raw), time.Now())
	}
}

// accountChanged runs after the parameters of Meta have been stored. Another account stops what was meant for the former one.
func (s *Server) accountChanged(ctx context.Context, keys []string) {
	for _, platform := range metaPlatforms {
		cfg, err := s.loadConfig()
		if err != nil {
			return
		}
		a, _ := meta.For(cfg, platform)
		if slices.Contains(keys, a.TokenKey) || slices.Contains(keys, "IG_LOGIN") && platform == "instagram" {
			s.saveKeyLife(ctx, platform, keyLife{Since: db.FormatTime(time.Now())})
		}
		if !slices.Contains(keys, a.UserKey) {
			continue
		}
		n, err := s.opts.Store.LoosenMetaChannel(ctx, platform, "Акаунт змінено, поки платформа обробляла відео. Перевірте, чи вийшов пост у попередньому акаунті", time.Now())
		if err != nil {
			s.feed.add("error", "Не вдалося зупинити чергу після зміни акаунта "+connectionName("meta:"+platform))
		} else if n > 0 {
			s.feed.add("warn", "Акаунт "+connectionName("meta:"+platform)+" змінено. Публікації, що вже оброблялися, чекають на вашу перевірку")
		}
	}
}

type socialView struct {
	Channel   *db.MetaDesk `json:"channel"` // nil: no channel publishes through the service
	Account   string       `json:"account"`
	Confirmed bool         `json:"confirmed"` // the account belongs to the channel
	Renewable bool         `json:"renewable"`
	Key       keyLife      `json:"key"`
}

func metaModule(name string) (string, bool) {
	platform, ok := strings.CutPrefix(name, "meta:")
	return platform, ok && slices.Contains(metaPlatforms, platform)
}

func (s *Server) social(ctx context.Context, platform string) (socialView, meta.Access, error) {
	cfg, err := s.loadConfig()
	if err != nil {
		return socialView{}, meta.Access{}, err
	}
	a, _ := meta.For(cfg, platform)
	v := socialView{Account: s.connection(ctx, cfg, "meta:"+platform).Account, Renewable: a.Renewable, Key: s.keyLife(ctx, platform)}
	desk, ok, err := s.opts.Store.OfficialChannel(ctx, platform)
	if err != nil || !ok {
		return v, a, err
	}
	v.Channel = &desk
	tie, err := s.opts.Store.MetaChannel(ctx, platform)
	v.Confirmed = tie.Account == desk.ID && tie.User == a.User || publisher.SameHandle(v.Account, desk.Handle)
	return v, a, err
}

func (s *Server) handleSocial(w http.ResponseWriter, r *http.Request) {
	platform, ok := metaModule(r.URL.Query().Get("check"))
	if !ok {
		writeErr(w, http.StatusBadRequest, errUnknownModule)
		return
	}
	v, _, err := s.social(r.Context(), platform)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, errors.New("не вдалося прочитати канал"))
		return
	}
	writeJSON(w, http.StatusOK, v)
}

// handleSocialConfirm records the word of the owner that the connected account is the one of the channel.
func (s *Server) handleSocialConfirm(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Check   string `json:"check"`
		Channel string `json:"channel"`
		Account string `json:"account"` // the name the owner saw
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	platform, ok := metaModule(body.Check)
	if !ok {
		writeErr(w, http.StatusBadRequest, errUnknownModule)
		return
	}
	s.connectMu.Lock()
	defer s.connectMu.Unlock()
	v, a, err := s.social(r.Context(), platform)
	if err == nil && (v.Channel == nil || v.Channel.ID != body.Channel || v.Account == "" || v.Account != body.Account || a.User == "") {
		err = errors.New("акаунт або канал уже змінено. Перевірте підключення ще раз")
	}
	if err == nil {
		err = s.opts.Store.TieMetaChannel(r.Context(), platform, db.MetaChannel{Account: v.Channel.ID, User: a.User}, time.Now())
	}
	if err != nil {
		writeErr(w, http.StatusConflict, err)
		return
	}
	s.feed.add("info", "Акаунт "+v.Account+" підтверджено для каналу "+v.Channel.Handle)
	s.handleSocialReply(w, r, platform)
}

func (s *Server) handleSocialReply(w http.ResponseWriter, r *http.Request, platform string) {
	v, _, err := s.social(r.Context(), platform)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, errors.New("не вдалося прочитати канал"))
		return
	}
	writeJSON(w, http.StatusOK, v)
}

func (s *Server) handleSocialRenew(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Check string `json:"check"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	platform, ok := metaModule(body.Check)
	if !ok {
		writeErr(w, http.StatusBadRequest, errUnknownModule)
		return
	}
	if got := s.renew(r.Context(), platform); got.Kind != connect.OK {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"error": got.Detail, "kind": got.Kind})
		return
	}
	s.handleSocialReply(w, r, platform)
}

// renew stores the key with the new term. The former key stays in force until the new one is written.
func (s *Server) renew(ctx context.Context, platform string) connect.Result {
	s.connectMu.Lock()
	defer s.connectMu.Unlock()
	cfg, err := s.loadConfig()
	if err != nil || cfg.VaultError() != nil {
		return connect.Result{Kind: connect.Setting, Detail: "Налаштування не читаються"}
	}
	a, _ := meta.For(cfg, platform)
	if config.FixedByProcess(a.TokenKey) {
		return connect.Result{Kind: connect.Setting, Detail: "Ключ задає змінна середовища Windows, тому програма його не змінює"}
	}
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	life := s.keyLife(ctx, platform)
	token, term, got := s.prober.Renew(ctx, cfg, platform)
	life.Tried, life.Trouble = db.FormatTime(time.Now()), got.Detail
	if got.Kind == connect.OK {
		events.Protect(token)
		if err := config.Save(s.opts.EnvPath, map[string]string{a.TokenKey: token}); err != nil && token != a.Token {
			got = connect.Result{Kind: connect.Setting, Detail: "Новий ключ не вдалося зберегти, діє попередній"}
			life.Trouble = got.Detail
		} else {
			life = keyLife{Since: life.Since, Until: db.FormatTime(time.Now().Add(term)), Tried: life.Tried}
		}
	}
	if got.Kind == connect.BadKey {
		s.remember(ctx, "meta:"+platform, got)
	}
	s.saveKeyLife(ctx, platform, life)
	return got
}

// renewKeys prolongs the keys that can be prolonged. The first time comes a day after connecting: before that Meta refuses.
func (s *Server) renewKeys(ctx context.Context, now time.Time) {
	cfg, err := s.loadConfig()
	if err != nil {
		return
	}
	for _, platform := range metaPlatforms {
		a, _ := meta.For(cfg, platform)
		if !a.Renewable || !connected(cfg, "meta:"+platform) || config.FixedByProcess(a.TokenKey) {
			continue
		}
		life := s.keyLife(ctx, platform)
		since, err := db.ParseTime(life.Since)
		if err != nil { // connected before the farm watched the terms
			s.saveKeyLife(ctx, platform, keyLife{Since: db.FormatTime(now)})
			continue
		}
		until, untilErr := db.ParseTime(life.Until)
		tried, triedErr := db.ParseTime(life.Tried)
		if now.Sub(since) < 25*time.Hour || untilErr == nil && until.Sub(now) > 30*24*time.Hour || triedErr == nil && now.Sub(tried) < 24*time.Hour {
			continue
		}
		name := connectionName("meta:" + platform)
		if got := s.renew(ctx, platform); got.Kind == connect.OK {
			s.feed.add("info", "Строк ключа "+name+" продовжено")
		} else {
			s.feed.add("warn", "Строк ключа "+name+" не продовжено: "+got.Detail)
			if got.Kind == connect.BadKey || got.Kind == connect.Denied || untilErr == nil && until.Sub(now) < 7*24*time.Hour {
				s.bot.Notify(ctx, "publisher:"+platform, "ACTION_REQUIRED · "+name+" · ключ скоро перестане діяти. Замініть його в «Налаштування → Підключення»", "")
			}
		}
	}
}
