package meta

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"farms/internal/config"
)

func TestEveryKeyGoesToItsOwnHost(t *testing.T) {
	set := func(pairs ...string) config.Config {
		c := config.Config{Extras: map[string]string{}}
		for i := 0; i < len(pairs); i += 2 {
			c.Extras[pairs[i]] = pairs[i+1]
		}
		return c
	}
	for name, tc := range map[string]struct {
		cfg              config.Config
		platform, base   string
		token            string
		renewable, fails bool
	}{
		"сторінка Facebook":      {cfg: set("META_ACCESS_TOKEN", "m", "IG_USER_ID", "1"), platform: "instagram", base: FacebookBase, token: "m"},
		"вхід Instagram":         {cfg: set("META_ACCESS_TOKEN", "m", "IG_USER_ID", "1", "IG_LOGIN", "instagram"), platform: "instagram", base: InstagramBase, token: "m", renewable: true},
		"власний ключ Threads":   {cfg: set("META_ACCESS_TOKEN", "m", "THREADS_ACCESS_TOKEN", "t", "THREADS_USER_ID", "2"), platform: "threads", base: ThreadsBase, token: "t", renewable: true},
		"стара ферма":            {cfg: set("META_ACCESS_TOKEN", "m", "THREADS_USER_ID", "2"), platform: "threads", base: ThreadsBase, token: "m"},
		"ключ Threads не для IG": {cfg: set("THREADS_ACCESS_TOKEN", "t", "IG_USER_ID", "1"), platform: "instagram", fails: true},
	} {
		c, err := New(tc.cfg, tc.platform)
		if tc.fails {
			if !errors.Is(err, ErrDisabled) {
				t.Error(name, err)
			}
			continue
		}
		if a, _ := For(tc.cfg, tc.platform); err != nil || c.base != tc.base || c.token != tc.token || a.Renewable != tc.renewable {
			t.Error(name, err, a)
		}
	}
}

func TestReach(t *testing.T) {
	status, header := 206, map[string]string{"Content-Range": "bytes 0-0/500"}
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Range") != "bytes=0-0" {
			t.Error("відео завантажується повністю")
		}
		for k, v := range header {
			w.Header().Set(k, v)
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte("x"))
	}))
	defer srv.Close()
	check := func(name string, want error, size int64) {
		t.Helper()
		if err := reach(context.Background(), srv.Client(), srv.URL+"/a/video.mp4", size); !errors.Is(err, want) {
			t.Error(name, err)
		}
	}
	check("той самий файл", nil, 500)
	check("інший файл", ErrOldVideo, 501)
	status, header = 200, map[string]string{"Content-Type": "text/html"}
	check("сторінка замість відео", ErrNoVideo, 500)
	status, header = 404, nil
	check("немає файла", ErrNoVideo, 500)
	status = 503
	check("сховище лежить", ErrStorage, 500)
	srv.Close()
	check("немає зв’язку", ErrStorage, 500)
	for _, address := range []string{"http://media.example.com/a", "https://user:pass@media.example.com", "https://192.168.1.5/a", "https://localhost/a", "https://nas.local/a"} {
		if Public(address) == nil {
			t.Error("прийнято", address)
		}
	}
}
