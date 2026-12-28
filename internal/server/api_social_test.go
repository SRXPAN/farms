package server

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"farms/internal/db"
)

// graphOf answers as the three hosts of Meta do. One key belongs to Instagram Login, another to a Facebook page.
func graphOf(t *testing.T, s *Server) (*services, map[string]string) {
	t.Helper()
	f := fake(t, s)
	extra := map[string]string{}
	common := s.prober.Address
	s.prober.Address = func(real string) string {
		return common(strings.Replace(real, "https://graph.instagram.com/", f.URL+"/ig/", 1))
	}
	f.reply = func(r *http.Request, key string) (int, string) {
		if r.Method != "GET" {
			t.Error("перевірка надіслала", r.Method, r.URL.Path)
		}
		if key == "" {
			key = r.URL.Query().Get("access_token")
		}
		path, own := strings.CutPrefix(r.URL.Path, "/ig")
		path = strings.TrimPrefix(strings.TrimPrefix(path, "/v24.0"), "/v1.0")
		if own != (key == "ig-login") && key != "" {
			return 400, `{"error":{"code":190}}` // the key of another host
		}
		if body, ok := extra[key+path]; ok {
			return 200, body
		}
		switch key + path {
		case "/": // the storage of videos
			return 403, ""
		case "ig-login/me", "ig-login/901":
			return 200, `{"user_id":"901","username":"farm.one"}`
		case "page-key/me/accounts":
			return 200, `{"data":[{"id":"55","name":"Перша"},{"id":"56","name":"Без Instagram"},{"id":"57","name":"Друга"}]}`
		case "page-key/55":
			return 200, `{"instagram_business_account":{"id":"801"},"id":"55"}`
		case "page-key/57":
			return 200, `{"instagram_business_account":{"id":"802"},"id":"57"}`
		case "page-key/56":
			return 200, `{"id":"56"}`
		case "page-key/801", "page-key/802":
			return 200, `{"username":"farm` + strings.TrimPrefix(path, "/") + `"}`
		case "threads-key/me", "threads-key/701":
			return 200, `{"id":"701","username":"farm.threads"}`
		case "ig-login/901/content_publishing_limit", "page-key/801/content_publishing_limit", "threads-key/701/threads_publishing_limit":
			return 200, `{"data":[{"quota_usage":3,"config":{"quota_total":100}}]}`
		}
		return 400, `{"error":{"code":190,"message":"bad ` + key + `"}}`
	}
	return f, extra
}

type socialReply struct {
	Options []struct {
		Value, Label, Note string
	}
	Also map[string]string
}

func TestAccountIsFoundByItsKey(t *testing.T) {
	s := connectFarm(t, "")
	graphOf(t, s)
	find := func(check, key, value string, want int) string {
		return post(t, s, "/api/integrations/options", map[string]any{"check": check, "values": map[string]string{key: value}}, want)
	}
	got := decode[socialReply](t, find("meta:instagram", "META_ACCESS_TOKEN", "ig-login", 200))
	if len(got.Options) != 1 || got.Options[0].Value != "901" || got.Options[0].Label != "@farm.one" || got.Also["IG_LOGIN"] != "instagram" {
		t.Fatal(got)
	}
	got = decode[socialReply](t, find("meta:instagram", "META_ACCESS_TOKEN", "page-key", 200))
	if len(got.Options) != 2 || got.Options[1].Value != "802" || got.Options[1].Note != "сторінка Друга" || got.Also["IG_LOGIN"] != "facebook" {
		t.Fatal(got)
	}
	if got = decode[socialReply](t, find("meta:threads", "THREADS_ACCESS_TOKEN", "threads-key", 200)); len(got.Options) != 1 || got.Options[0].Value != "701" {
		t.Fatal(got)
	}
	if body := find("meta:threads", "THREADS_ACCESS_TOKEN", "expired-key", 422); !strings.Contains(body, "bad_key") || strings.Contains(body, "expired-key") {
		t.Fatal(body)
	}
	if value(t, s, "META_ACCESS_TOKEN")+value(t, s, "THREADS_ACCESS_TOKEN") != "" {
		t.Fatal("пошук зберіг ключ")
	}
}

func TestMetaCheckKnowsWhatPublishingNeeds(t *testing.T) {
	s := connectFarm(t, "")
	_, extra := graphOf(t, s)
	set := map[string]string{"META_ACCESS_TOKEN": "ig-login", "IG_USER_ID": "901", "META_MEDIA_BASE_URL": "https://media.example.com"}
	if body := save(t, s, "meta:instagram", set, 422); !strings.Contains(body, "вхід Instagram") {
		t.Fatal(body)
	}
	set["IG_LOGIN"] = "instagram"
	delete(set, "META_MEDIA_BASE_URL")
	if body := save(t, s, "meta:instagram", set, 422); !strings.Contains(body, "адресу сховища") {
		t.Fatal(body)
	}
	set["META_MEDIA_BASE_URL"] = "https://192.168.0.7"
	if body := save(t, s, "meta:instagram", set, 422); !strings.Contains(body, "у вашій мережі") {
		t.Fatal(body)
	}
	set["META_MEDIA_BASE_URL"] = "https://media.example.com"
	extra["ig-login/901/content_publishing_limit"] = `{"error":{"code":10}}`
	if body := save(t, s, "meta:instagram", set, 422); !strings.Contains(body, "permission") {
		t.Fatal(body)
	}
	extra["ig-login/901/content_publishing_limit"] = `{"data":[{"quota_usage":100,"config":{"quota_total":100}}]}`
	if body := save(t, s, "meta:instagram", set, 200); !strings.Contains(body, `"limit"`) || !strings.Contains(body, "@farm.one") {
		t.Fatal(body)
	}
}

func officialChannel(t *testing.T, s *Server, platform, handle string) db.PlatformAccount {
	t.Helper()
	ctx, now := context.Background(), time.Now()
	brand, err := s.opts.Store.CreateBrand(ctx, db.Brand{Name: "Перший бренд", Slug: "first-" + platform, Niche: "tech", Language: "uk-UA", MarketCountry: "UA", TargetTimezone: "UTC"}, now)
	if err != nil {
		t.Fatal(err)
	}
	a, err := s.opts.Store.CreateAccount(ctx, db.PlatformAccount{BrandID: brand.ID, Platform: platform, Handle: handle, ExecutionMode: "official_api",
		AccountStatus: "ACTIVE", MaxPostsPerDay: 3, PostingWindowStart: "00:00", PostingWindowEnd: "23:59"}, now)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func TestOwnerConfirmsAnotherAccount(t *testing.T) {
	s := connectFarm(t, "")
	graphOf(t, s)
	a := officialChannel(t, s, "threads", "@old.name")
	save(t, s, "meta:threads", map[string]string{"THREADS_ACCESS_TOKEN": "threads-key", "THREADS_USER_ID": "701", "META_MEDIA_BASE_URL": "https://media.example.com"}, 200)
	view := func() string {
		rec := do(t, s.Handler(), "GET", "/api/integrations/channel?check=meta:threads", nil, nil)
		if rec.Code != 200 {
			t.Fatal(rec.Body)
		}
		return rec.Body.String()
	}
	if body := view(); !strings.Contains(body, `"confirmed":false`) || !strings.Contains(body, "Перший бренд") || !strings.Contains(body, `"renewable":true`) || strings.Contains(body, "threads-key") {
		t.Fatal(body)
	}
	post(t, s, "/api/integrations/channel", map[string]string{"check": "meta:threads", "channel": a.ID, "account": "@somebody"}, 409)
	post(t, s, "/api/integrations/channel", map[string]string{"check": "meta:threads", "channel": a.ID, "account": "@farm.threads"}, 200)
	if body := view(); !strings.Contains(body, `"confirmed":true`) {
		t.Fatal(body)
	}
	// Another account at the platform needs another word.
	save(t, s, "meta:threads", map[string]string{"THREADS_USER_ID": "999"}, 422)
	post(t, s, "/api/integrations/disconnect", map[string]string{"check": "meta:threads"}, 200)
	if body := view(); !strings.Contains(body, `"confirmed":false`) {
		t.Fatal(body)
	}
}

// The key is prolonged a day after connecting and later a month before its end. A refusal keeps the present key.
func TestKeysAreProlonged(t *testing.T) {
	s := connectFarm(t, "")
	_, extra := graphOf(t, s)
	ctx, now := context.Background(), time.Now()
	save(t, s, "meta:threads", map[string]string{"THREADS_ACCESS_TOKEN": "threads-key", "THREADS_USER_ID": "701", "META_MEDIA_BASE_URL": "https://media.example.com"}, 200)
	s.renewKeys(ctx, now)
	if s.keyLife(ctx, "threads").Tried != "" {
		t.Fatal("ключ продовжено в день підключення")
	}
	s.renewKeys(ctx, now.Add(26*time.Hour))
	if life := s.keyLife(ctx, "threads"); life.Trouble == "" || value(t, s, "THREADS_ACCESS_TOKEN") != "threads-key" {
		t.Fatal(life)
	}
	extra["threads-key/refresh_access_token"] = fmt.Sprintf(`{"access_token":%q,"token_type":"bearer","expires_in":5184000}`, "threads-next")
	s.renewKeys(ctx, now.Add(52*time.Hour))
	life := s.keyLife(ctx, "threads")
	if value(t, s, "THREADS_ACCESS_TOKEN") != "threads-next" || life.Until == "" || life.Trouble != "" {
		t.Fatal(life)
	}
	s.renewKeys(ctx, now.Add(20*24*time.Hour)) // 40 days are left: nobody is asked, the simulator does not know the new key
	if got := s.keyLife(ctx, "threads"); got != life {
		t.Fatal(got)
	}
	body := post(t, s, "/api/integrations/renew", map[string]string{"check": "meta:threads"}, 422)
	if strings.Contains(body, "threads-next") || strings.Contains(body, url.QueryEscape("access_token=")) {
		t.Fatal(body)
	}
}
