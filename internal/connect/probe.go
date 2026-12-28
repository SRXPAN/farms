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
	"farms/internal/meta"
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
		"llm": p.model, "llm:local": p.localModel, "stocks:pexels": p.pexels, "stocks:pixabay": p.pixabay, "telegram": p.telegram,
		"meta:instagram": p.instagram, "meta:threads": p.threads, "tracker": p.tracker, "healthchecks": p.healthchecks,
	}
}

type reply struct {
	status int
	body   []byte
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
	return reply{resp.StatusCode, out}, err == nil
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
	name := map[string]string{config.ProviderGemini: "Google Gemini", config.ProviderOpenAI: "Сервер OpenAI", config.ProviderLMStudio: "LM Studio", config.ProviderOllama: "Ollama"}[c.LLMProvider]
	return p.models(ctx, name, c.PrimaryLLM())
}

func (p Prober) localModel(ctx context.Context, c config.Config) Result {
	ep, on := c.LocalLLM()
	if !on {
		return Result{Kind: Setting, Detail: "Локальну модель вимкнено"}
	}
	return p.models(ctx, "LM Studio", ep)
}

// The list of models costs nothing, unlike a completion, and also tells whether the chosen model exists.
func (p Prober) models(ctx context.Context, service string, ep config.LLMEndpoint) Result {
	got, ok := p.ask(ctx, "GET", strings.TrimRight(ep.BaseURL, "/")+"/models", bearer(ep.APIKey), nil)
	if !ok {
		if ep.IsLocal() {
			return Result{Kind: Network, Detail: service + " не відповідає. Запустіть його сервер на цьому комп’ютері"}
		}
		return offline(service)
	}
	switch {
	case got.status == 400: // Gemini answers this way to a key of a wrong form
		return byStatus(service, 401)
	case got.status == 404:
		return Result{Kind: Setting, Detail: "За цією адресою немає сервера моделі"}
	case got.status != 200:
		return byStatus(service, got.status)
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

func (p Prober) pexels(ctx context.Context, c config.Config) Result {
	got, ok := p.ask(ctx, "GET", "https://api.pexels.com/v1/videos/search?query=nature&per_page=1", map[string]string{"Authorization": c.Value("PEXELS_API_KEY")}, nil)
	if !ok {
		return offline("Pexels")
	}
	if got.status != 200 {
		return byStatus("Pexels", got.status)
	}
	return Result{Kind: OK, Detail: "Pexels приймає ключ"}
}

func (p Prober) pixabay(ctx context.Context, c config.Config) Result {
	got, ok := p.ask(ctx, "GET", "https://pixabay.com/api/videos/?"+url.Values{"key": {c.Value("PIXABAY_API_KEY")}, "q": {"nature"}, "per_page": {"3"}}.Encode(), nil, nil)
	if !ok {
		return offline("Pixabay")
	}
	if got.status == 400 {
		return byStatus("Pixabay", 401)
	}
	if got.status != 200 {
		return byStatus("Pixabay", got.status)
	}
	return Result{Kind: OK, Detail: "Pixabay приймає ключ"}
}

// The bot introduces itself and looks at the chat. No message is sent.
func (p Prober) telegram(ctx context.Context, c config.Config) Result {
	if telegram.FromConfig(c) == nil {
		return Result{Kind: Setting, Detail: "Потрібні ключ бота й числовий номер чату"}
	}
	base := "https://api.telegram.org/bot" + c.TelegramBotToken + "/"
	var bot struct {
		Result struct {
			Username string `json:"username"`
		} `json:"result"`
	}
	got, ok := p.ask(ctx, "POST", base+"getMe", nil, struct{}{})
	if !ok {
		return offline("Telegram")
	}
	if got.status == 404 {
		got.status = 401 // the form of the token itself is wrong
	}
	if got.status != 200 || json.Unmarshal(got.body, &bot) != nil {
		return byStatus("Telegram", got.status)
	}
	account := "@" + bot.Result.Username
	got, ok = p.ask(ctx, "POST", base+"getChat", nil, map[string]string{"chat_id": c.TelegramChatID})
	switch {
	case !ok:
		return offline("Telegram")
	case got.status == 400 || got.status == 403:
		return Result{Kind: Setting, Account: account, Detail: "Ключ бота правильний, але бот не бачить цього чату. Напишіть боту /start і перевірте номер чату"}
	case got.status != 200:
		return byStatus("Telegram", got.status)
	}
	return Result{Kind: OK, Account: account, Detail: "Бот " + account + " бачить ваш чат"}
}

func (p Prober) instagram(ctx context.Context, c config.Config) Result {
	return p.meta(ctx, c, "instagram", "Instagram", "https://graph.facebook.com/v24.0/"+c.Value("IG_USER_ID")+"?fields=username")
}

func (p Prober) threads(ctx context.Context, c config.Config) Result {
	return p.meta(ctx, c, "threads", "Threads", "https://graph.threads.net/v1.0/"+c.Value("THREADS_USER_ID")+"?fields=id,username")
}

func (p Prober) meta(ctx context.Context, c config.Config, platform, service, address string) Result {
	if _, err := meta.New(c, platform); err != nil {
		return Result{Kind: Setting, Detail: "Потрібні ключ доступу й числовий номер акаунта"}
	}
	got, ok := p.ask(ctx, "GET", address, bearer(c.Value("META_ACCESS_TOKEN")), nil)
	if !ok {
		return offline(service)
	}
	var out struct {
		Username string `json:"username"`
		Error    struct {
			Code int `json:"code"`
		} `json:"error"`
	}
	_ = json.Unmarshal(got.body, &out)
	switch code := out.Error.Code; {
	case got.status == 200 && code == 0:
		account := ""
		if out.Username != "" {
			account = "@" + out.Username
		}
		return Result{Kind: OK, Account: account, Detail: strings.TrimSpace(service + " приймає ключ " + account)}
	case code == 190:
		return Result{Kind: BadKey, Detail: service + ": ключ недійсний або його строк минув. Створіть новий у кабінеті Meta"}
	case code == 4 || code == 17:
		return byStatus(service, 429)
	case code == 10 || code >= 200 && code <= 299:
		return byStatus(service, 403)
	case code == 100:
		return Result{Kind: Setting, Detail: service + ": ключ не бачить акаунта з таким номером. Перевірте номер акаунта"}
	}
	return byStatus(service, got.status)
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
