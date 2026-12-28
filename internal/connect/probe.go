// Package connect asks a service whether a key works. Every question is free, reads only and sends nothing of the farm:
// a list of models, one search result, the name of the bot or the account. The answers are told apart so the owner knows
// what to do next, and no answer carries the key or an address with it.
package connect

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"farms/internal/config"
	"farms/internal/telegram"
	"farms/internal/tracker"
)

// Kind is the reason of an answer.
type Kind string

const (
	OK      Kind = "ok"
	BadKey  Kind = "bad_key"    // the service does not know this key
	Denied  Kind = "permission" // the key is right, but it may not do what the farm needs
	Limit   Kind = "limit"      // the key is right, the quota is used up for now
	Network Kind = "network"    // no answer, nothing is known about the key
	Setting Kind = "setting"    // another field is wrong: the model, the address, the chat
)

// Result is what the card shows.
type Result struct {
	Kind    Kind   `json:"kind"`
	Account string `json:"account,omitempty"` // who the key belongs to, as the service calls it
	Detail  string `json:"detail"`
}

// Works reports whether the key may replace the present one.
func (r Result) Works() bool { return r.Kind == OK || r.Kind == Limit }

// Prober sends the questions. Address lets a test put a simulator in place of a service.
type Prober struct {
	Client  *http.Client
	Address func(real string) string
}

// New returns a prober for the real services. It never follows a redirect: a key must not travel to another host.
func New() Prober {
	return Prober{Client: &http.Client{Timeout: 12 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}

// Services lists the connections that can be asked without cost.
func (p Prober) Services() map[string]func(context.Context, config.Config) Result {
	return map[string]func(context.Context, config.Config) Result{
		"llm": p.model, "llm:local": p.localModel, "stocks:pexels": p.sample("stocks:pexels"), "stocks:pixabay": p.sample("stocks:pixabay"),
		"stocks:commons": p.sample("stocks:commons"), "research": p.research, "telegram": p.telegram,
		"meta:instagram": p.meta("instagram"), "meta:threads": p.meta("threads"), "tracker": p.tracker, "art:fal": p.fal, "healthchecks": p.healthchecks, "bgutil:pot": p.helper,
	}
}

type reply struct {
	status int
	body   []byte
	header http.Header
}

func (p Prober) ask(ctx context.Context, method, address string, header map[string]string, body any) (reply, bool) {
	if p.Address != nil {
		address = p.Address(address)
	}
	var data []byte
	if body != nil {
		data, _ = json.Marshal(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, address, bytes.NewReader(data))
	if err != nil {
		return reply{}, false
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("User-Agent", "Frankenstein-Farm/1.0")
	for name, value := range header {
		req.Header.Set(name, value)
	}
	resp, err := p.Client.Do(req)
	if err != nil {
		return reply{}, false // the text of the error may hold the address together with the key
	}
	defer resp.Body.Close()
	out, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	return reply{resp.StatusCode, out, resp.Header}, err == nil
}

func bearer(key string) map[string]string {
	if key == "" {
		return nil
	}
	return map[string]string{"Authorization": "Bearer " + key}
}

func offline(service string) Result {
	return Result{Kind: Network, Detail: service + " не відповідає. Перевірте інтернет або фаєрвол і повторіть"}
}

// byStatus explains the codes all services share.
func byStatus(service string, status int) Result {
	switch {
	case status == 401:
		return Result{Kind: BadKey, Detail: service + " не приймає цей ключ. Скопіюйте його ще раз у кабінеті сервісу"}
	case status == 403:
		return Result{Kind: Denied, Detail: service + " знає ключ, але не дає доступу. Перевірте його дозволи в кабінеті"}
	case status == 402 || status == 429:
		return Result{Kind: Limit, Detail: service + " приймає ключ, але ліміт зараз вичерпано"}
	case status >= 500:
		return Result{Kind: Network, Detail: service + " тимчасово не працює (код " + strconv.Itoa(status) + "). Спробуйте пізніше"}
	}
	return Result{Kind: Setting, Detail: service + " відповідає незвично (код " + strconv.Itoa(status) + "). Перевірте адресу й ключ"}
}

func (p Prober) model(ctx context.Context, c config.Config) Result {
	return p.models(ctx, c.PrimaryLLM())
}

func (p Prober) localModel(ctx context.Context, c config.Config) Result {
	ep, on := c.LocalLLM()
	if !on {
		return Result{Kind: Setting, Detail: "Локальну модель вимкнено"}
	}
	return p.models(ctx, ep)
}

// The list of models costs nothing, unlike a completion, and also tells whether the chosen model exists.
func (p Prober) models(ctx context.Context, ep config.LLMEndpoint) Result {
	service := serviceOf(ep)
	got, ok := p.ask(ctx, "GET", strings.TrimRight(ep.BaseURL, "/")+"/models", bearer(ep.APIKey), nil)
	if answer := modelReply(service, ep, got, ok); !answer.Works() {
		return answer
	}
	var list struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if json.Unmarshal(got.body, &list) != nil || len(list.Data) == 0 {
		return Result{Kind: OK, Detail: service + " приймає підключення"}
	}
	short := func(id string) string { return strings.TrimPrefix(id, "models/") }
	for _, m := range list.Data {
		if short(m.ID) == short(ep.Model) || strings.TrimSuffix(m.ID, ":latest") == ep.Model {
			return Result{Kind: OK, Detail: service + " приймає підключення, модель доступна"}
		}
	}
	return Result{Kind: Setting, Detail: "Підключення працює, але моделі " + ep.Model + " немає у списку сервісу. Виправте назву моделі"}
}

// TelegramBot asks a bot who it is and whether another service receives its messages. That service is never cut off here.
func (p Prober) TelegramBot(ctx context.Context, c config.Config, token string) (telegram.Identity, Result) {
	set, err := c.Telegram()
	if set.API == "" {
		return telegram.Identity{}, Result{Kind: Setting, Detail: err.Error()}
	}
	base := set.API + "/bot" + token + "/"
	var me struct {
		Result struct {
			ID        int64  `json:"id"`
			Username  string `json:"username"`
			FirstName string `json:"first_name"`
		} `json:"result"`
	}
	got, ok := p.ask(ctx, "POST", base+"getMe", nil, struct{}{})
	if !ok {
		return telegram.Identity{}, offline("Telegram")
	}
	if got.status == 404 {
		got.status = 401 // the form of the token itself is wrong
	}
	if got.status != 200 || json.Unmarshal(got.body, &me) != nil || me.Result.Username == "" {
		return telegram.Identity{}, byStatus("Telegram", got.status)
	}
	bot := telegram.Identity{ID: me.Result.ID, Username: me.Result.Username, Name: me.Result.FirstName}
	var hook struct {
		Result struct {
			URL string `json:"url"`
		} `json:"result"`
	}
	if got, ok = p.ask(ctx, "POST", base+"getWebhookInfo", nil, struct{}{}); !ok {
		return bot, offline("Telegram")
	}
	if got.status != 200 || json.Unmarshal(got.body, &hook) != nil {
		return bot, byStatus("Telegram", got.status)
	}
	if hook.Result.URL != "" {
		return bot, Result{Kind: Setting, Account: "@" + bot.Username, Detail: "Бот @" + bot.Username + " уже працює з іншим сервісом (webhook). Програма нічого в ньому не змінила. Від’єднайте його там або створіть для ферми окремого бота"}
	}
	return bot, Result{Kind: OK, Account: "@" + bot.Username, Detail: "Бот @" + bot.Username + " відповідає"}
}

// The bot introduces itself and looks at the chat. No message is sent.
func (p Prober) telegram(ctx context.Context, c config.Config) Result {
	if telegram.FromConfig(c) == nil {
		return Result{Kind: Setting, Detail: "Потрібні ключ бота й прив’язаний чат"}
	}
	bot, answer := p.TelegramBot(ctx, c, c.TelegramBotToken)
	if !answer.Works() {
		return answer
	}
	account := "@" + bot.Username
	set, _ := c.Telegram()
	got, ok := p.ask(ctx, "POST", set.API+"/bot"+c.TelegramBotToken+"/getChat", nil, map[string]string{"chat_id": c.TelegramChatID})
	switch {
	case !ok:
		return offline("Telegram")
	case got.status == 400 || got.status == 403:
		return Result{Kind: Setting, Account: account, Detail: "Ключ бота правильний, але бот не бачить цього чату. Відкрийте бота в Telegram, натисніть «Запустити» і повторіть"}
	case got.status != 200:
		return byStatus("Telegram", got.status)
	}
	return Result{Kind: OK, Account: account, Detail: "Бот " + account + " бачить ваш чат"}
}

func (p Prober) tracker(ctx context.Context, c config.Config) Result {
	t, err := tracker.New(c)
	if err != nil || t.Origin == "" {
		return Result{Kind: Setting, Detail: "Адреса має починатися з https:// і не мати шляху. Обидва ключі — різні, від 32 символів"}
	}
	key := c.Value("TRACKER_PULL_TOKEN")
	if key == "" {
		key = c.Value("TRACKER_API_TOKEN")
	}
	got, ok := p.ask(ctx, "GET", t.Origin+"/events?after=0", bearer(key), nil)
	if !ok {
		return offline("Трекер")
	}
	if got.status != 200 {
		return byStatus("Трекер", got.status)
	}
	var page struct {
		Events *json.RawMessage `json:"events"`
	}
	if json.Unmarshal(got.body, &page) != nil || page.Events == nil {
		return Result{Kind: Setting, Detail: "За цією адресою немає трекера"}
	}
	return Result{Kind: OK, Detail: "Трекер віддає переходи"}
}

// TrackerLink opens a test link the way a browser does before a click: the tracker checks the signature and counts nothing.
func (p Prober) TrackerLink(ctx context.Context, c config.Config, brand, offer string) Result {
	t, err := tracker.New(c)
	link := t.TestLink(brand, offer)
	if err != nil || link == "" {
		return Result{Kind: OK, Detail: "Трекер віддає переходи"}
	}
	got, ok := p.ask(ctx, "GET", link, map[string]string{"Sec-Purpose": "prefetch"}, nil)
	switch {
	case !ok:
		return offline("Трекер")
	case got.status == 204:
		return Result{Kind: OK, Detail: "Трекер віддає переходи і приймає ваші посилання"}
	case got.status == 404 || got.status == 403:
		return Result{Kind: Setting, Detail: "Трекер віддає переходи, але відхиляє посилання. Ключ підпису або адреса пропозиції бренду в ньому інші"}
	}
	return byStatus("Трекер", got.status)
}

// The address with /log writes a line into the journal of the check and does not change its status.
func (p Prober) healthchecks(ctx context.Context, c config.Config) Result {
	asked := false
	for _, key := range []string{"HEALTHCHECKS_CYCLE_URL", "HEALTHCHECKS_BACKUP_URL"} {
		address := c.Value(key)
		if address == "" {
			continue
		}
		u, err := url.Parse(address)
		if err != nil || u.Scheme != "https" || u.Host == "" {
			return Result{Kind: Setting, Detail: "Адреса Healthchecks має починатися з https://"}
		}
		asked = true
		got, ok := p.ask(ctx, "POST", strings.TrimRight(address, "/")+"/log", nil, nil)
		switch {
		case !ok:
			return offline("Healthchecks")
		case got.status == 404 || got.status == 400:
			return Result{Kind: BadKey, Detail: "Healthchecks не знає такої перевірки. Скопіюйте її адресу ще раз"}
		case got.status/100 != 2:
			return byStatus("Healthchecks", got.status)
		}
	}
	if !asked {
		return Result{Kind: Setting, Detail: "Вставте адресу хоча б однієї перевірки"}
	}
	return Result{Kind: OK, Detail: "Healthchecks приймає сигнали"}
}
