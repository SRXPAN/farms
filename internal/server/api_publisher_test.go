package server

import (
	"context"
	"encoding/json"
	"farms/internal/db"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPublisherSettingsAndScreenshot(t *testing.T) {
	s, store, root := newTestServer(t)
	h := s.Handler()
	ctx := context.Background()
	brand, err := store.CreateBrand(ctx, db.Brand{Slug: "test", Name: "Test", Language: "en-US", Niche: "n", MarketCountry: "US", TargetTimezone: "UTC"}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	rec := do(t, h, "POST", "/api/accounts", map[string]string{"brand_id": brand.ID, "platform": "tiktok", "handle": "@test", "publish_mode": "camoufox", "proxy_env_key": "PROXY_TEST", "default_visibility": "draft"}, nil)
	if rec.Code != 201 {
		t.Fatal(rec.Body)
	}
	var list []db.PublisherAccount
	rec = do(t, h, "GET", "/api/accounts", nil, nil)
	if err = json.Unmarshal(rec.Body.Bytes(), &list); err != nil || len(list) != 1 {
		t.Fatal(err, rec.Body)
	}
	a := list[0]
	if a.Session != "NEEDS_LOGIN" || a.Mode != "camoufox" || a.ProfileDir != "data/profiles/"+a.ID || a.Visibility != "draft" || a.ProxyKey != "PROXY_TEST" {
		t.Fatal(a)
	}
	url := "/api/accounts/" + a.ID + "/publisher"
	rec = do(t, h, "POST", url, map[string]string{"publish_mode": "camoufox", "proxy_env_key": "invalid:secret@host"}, nil)
	if rec.Code != 400 || strings.Contains(rec.Body.String(), "secret") {
		t.Fatal("proxy validation")
	}
	get := func(path string, want int) {
		t.Helper()
		if err = store.SetSession(ctx, a.ID, "ACTION_REQUIRED", path); err != nil {
			t.Fatal(err)
		}
		r := do(t, h, "GET", "/media/publisher/"+a.ID, nil, nil)
		if r.Code != want {
			t.Fatal(r.Code)
		}
	}
	get(filepath.Join(root, "data", "factory.db"), 404)
	path := filepath.Join(root, "logs", "publisher", "test.png")
	if err = os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path, []byte("png"), 0600); err != nil {
		t.Fatal(err)
	}
	get(path, 200)
	rec = do(t, h, "POST", url, map[string]string{"publish_mode": "camoufox", "proxy_env_key": "PROXY_NEW"}, nil)
	a, err = store.PublisherAccount(ctx, a.ID)
	if rec.Code != 200 || err != nil || a.Session != "NEEDS_LOGIN" || a.Visibility != "private" {
		t.Fatal(rec.Body, err, a)
	}
}
