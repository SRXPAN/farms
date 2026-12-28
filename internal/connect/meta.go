package connect

import (
	"context"
	"encoding/json"
	"net/url"
	"strings"
	"time"

	"farms/internal/config"
	"farms/internal/meta"
)

var metaNames = map[string]string{"instagram": "Instagram", "threads": "Threads"}

type metaReply struct {
	ID       string `json:"id"`
	UserID   string `json:"user_id"`
	Username string `json:"username"`
	Name     string `json:"name"`
	Account  struct {
		ID string `json:"id"`
	} `json:"instagram_business_account"`
	Data []struct {
		ID     string `json:"id"`
		Name   string `json:"name"`
		Used   int    `json:"quota_usage"`
		Config struct {
			Total int `json:"quota_total"`
		} `json:"config"`
	} `json:"data"`
	Error struct {
		Code int `json:"code"`
	} `json:"error"`
	Token   string `json:"access_token"`
	Seconds int64  `json:"expires_in"`
}

// graph reads one address of the Graph API and sorts the refusals.
func (p Prober) graph(ctx context.Context, service, address, token string) (metaReply, Result) {
	var out metaReply
	got, ok := p.ask(ctx, "GET", address, bearer(token), nil)
	if !ok {
		return out, offline(service)
	}
	_ = json.Unmarshal(got.body, &out)
	switch code := out.Error.Code; {
	case got.status == 200 && code == 0:
		return out, Result{Kind: OK}
	case meta.Fault(code) == meta.ErrKey:
		return out, Result{Kind: BadKey, Detail: service + ": ключ недійсний або його строк минув. Створіть новий у кабінеті Meta"}
	case meta.Fault(code) == meta.ErrLimit:
		return out, byStatus(service, 429)
	case meta.Fault(code) == meta.ErrDenied:
		return out, byStatus(service, 403)
	case code == 100:
		return out, Result{Kind: Setting, Detail: service + ": ключ не бачить акаунта з таким номером. Натисніть «Знайти акаунт»"}
	}
	return out, byStatus(service, got.status)
}

// meta checks the key, the account, the permission to publish and the storage of videos. Nothing is created or sent.
func (p Prober) meta(platform string) func(context.Context, config.Config) Result {
	service := metaNames[platform]
	return func(ctx context.Context, c config.Config) Result {
		if _, err := meta.New(c, platform); err != nil {
			return Result{Kind: Setting, Detail: "Потрібні ключ доступу й числовий номер акаунта"}
		}
		a, _ := meta.For(c, platform)
		who, answer := p.graph(ctx, service, a.Base+a.User+"?fields=username", a.Token)
		if answer.Kind == BadKey && platform == "instagram" && !a.Renewable {
			if _, other := p.graph(ctx, service, meta.InstagramBase+"me?fields=user_id,username", a.Token); other.Kind == OK {
				return Result{Kind: Setting, Detail: "Цей ключ створено через вхід Instagram. Натисніть «Знайти акаунт», і програма сама вибере правильний спосіб"}
			}
		}
		if answer.Kind != OK {
			return answer
		}
		account := ""
		if who.Username != "" {
			account = "@" + who.Username
		}
		// The limit is given only to a key that may publish, so the question also checks the permission.
		path := "/content_publishing_limit"
		if platform == "threads" {
			path = "/threads_publishing_limit"
		}
		limit, answer := p.graph(ctx, service, a.Base+a.User+path+"?fields=quota_usage,config", a.Token)
		if answer.Kind == Denied {
			return Result{Kind: Denied, Account: account, Detail: service + ": ключ бачить акаунт, але не має дозволу публікувати. Додайте дозвіл на публікацію в кабінеті Meta"}
		}
		if answer.Kind == OK && len(limit.Data) > 0 {
			if d := limit.Data[0]; d.Config.Total > 0 && d.Used >= d.Config.Total {
				return Result{Kind: Limit, Account: account, Detail: service + " приймає ключ, але денний ліміт публікацій зараз вичерпано"}
			}
		}
		if problem := p.storage(ctx, c); problem != "" {
			return Result{Kind: Setting, Account: account, Detail: "Ключ працює, але публікувати ще не можна: " + problem}
		}
		return Result{Kind: OK, Account: account, Detail: strings.TrimSpace(service + " приймає ключ " + account)}
	}
}

func (p Prober) storage(ctx context.Context, c config.Config) string {
	address := strings.TrimRight(c.Value("META_MEDIA_BASE_URL"), "/")
	if address == "" {
		return "вкажіть адресу сховища, звідки Meta завантажить відео"
	}
	if err := meta.Public(address); err != nil {
		return err.Error()
	}
	if got, ok := p.ask(ctx, "GET", address+"/", nil, nil); !ok || got.status >= 500 {
		return "сховище відео не відповідає"
	}
	return ""
}

// Accounts finds the accounts of a key and the way it was issued, so nobody looks for a number or guesses a host.
func (p Prober) Accounts(platform string) func(context.Context, config.Config) ([]Option, Result, map[string]string) {
	service := metaNames[platform]
	return func(ctx context.Context, c config.Config) ([]Option, Result, map[string]string) {
		a, _ := meta.For(c, platform)
		if a.Token == "" {
			return nil, Result{Kind: Setting, Detail: "Спершу вставте ключ"}, nil
		}
		if platform == "threads" {
			me, answer := p.graph(ctx, service, a.Base+"me?fields=id,username", a.Token)
			if answer.Kind != OK {
				return nil, answer, nil
			}
			return []Option{{Value: me.ID, Label: "@" + me.Username}}, Result{Kind: OK, Detail: "Знайдено @" + me.Username}, nil
		}
		me, answer := p.graph(ctx, service, meta.InstagramBase+"me?fields=user_id,username", a.Token)
		if answer.Kind == OK && me.UserID != "" {
			return []Option{{Value: me.UserID, Label: "@" + me.Username}}, Result{Kind: OK, Detail: "Знайдено @" + me.Username}, map[string]string{"IG_LOGIN": meta.ByInstagram}
		}
		if answer.Kind == Network {
			return nil, answer, nil
		}
		pages, answer := p.graph(ctx, service, meta.FacebookBase+"me/accounts?fields=id,name&limit=50", a.Token)
		if answer.Kind != OK {
			return nil, answer, nil
		}
		var out []Option
		for _, page := range pages.Data {
			linked, answer := p.graph(ctx, service, meta.FacebookBase+url.PathEscape(page.ID)+"?fields=instagram_business_account", a.Token)
			if answer.Kind != OK || linked.Account.ID == "" {
				continue
			}
			who, _ := p.graph(ctx, service, meta.FacebookBase+url.PathEscape(linked.Account.ID)+"?fields=username", a.Token)
			o := Option{Value: linked.Account.ID, Label: linked.Account.ID, Note: "сторінка " + page.Name}
			if who.Username != "" {
				o.Label = "@" + who.Username
			}
			out = append(out, o)
		}
		if len(out) == 0 {
			return nil, Result{Kind: Setting, Detail: "Ключ діє, але професійного акаунта Instagram у нього немає. Прив’яжіть акаунт до сторінки Facebook або створіть ключ через вхід Instagram"}, nil
		}
		return out, Result{Kind: OK, Detail: "Акаунт знайдено"}, map[string]string{"IG_LOGIN": "facebook"}
	}
}

// Renew asks the platform for a key with a new term. Meta gives it for a key older than a day and not expired yet.
func (p Prober) Renew(ctx context.Context, c config.Config, platform string) (string, time.Duration, Result) {
	a, err := meta.For(c, platform)
	if err != nil || !a.Renewable || a.Token == "" {
		return "", 0, Result{Kind: Setting, Detail: "Цей ключ програма продовжити не може. Створіть новий у кабінеті Meta"}
	}
	grant, base := "ig_refresh_token", "https://graph.instagram.com/"
	if platform == "threads" {
		grant, base = "th_refresh_token", "https://graph.threads.net/"
	}
	got, answer := p.graph(ctx, metaNames[platform], base+"refresh_access_token?"+url.Values{"grant_type": {grant}, "access_token": {a.Token}}.Encode(), "")
	if answer.Kind != OK {
		return "", 0, answer
	}
	if got.Token == "" || got.Seconds <= 0 || strings.ContainsAny(got.Token, " \r\n\t\"'") {
		return "", 0, Result{Kind: Network, Detail: metaNames[platform] + " не віддає нового строку. Програма повторить пізніше"}
	}
	return got.Token, time.Duration(got.Seconds) * time.Second, Result{Kind: OK}
}
