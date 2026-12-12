package meta

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"farms/internal/config"
)

func TestMeta(t *testing.T) {
	token := "example-test-credential"
	t.Setenv("META_ACCESS_TOKEN", token)
	t.Setenv("IG_USER_ID", "123")
	t.Setenv("THREADS_USER_ID", "456")
	cfg := config.Config{Extras: map[string]string{"META_ACCESS_TOKEN": token}}
	for _, platform := range []string{"instagram", "threads"} {
		c, err := New(cfg, platform)
		if err != nil {
			t.Fatal(err)
		}
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if strings.Contains(r.URL.String(), token) || r.Header.Get("Authorization") != "Bearer "+token {
				t.Error("bad authorization")
			}
			switch r.URL.Path {
			case "/123/media", "/456/threads":
				if r.FormValue("video_url") == "" {
					t.Error("missing video")
				}
				fmt.Fprint(w, `{"id":"789"}`)
			case "/789":
				fmt.Fprint(w, `{"status":"FINISHED","status_code":"FINISHED"}`)
			case "/123/media_publish", "/456/threads_publish":
				fmt.Fprint(w, `{"id":"999"}`)
			default:
				http.Error(w, token, 401)
			}
		}))
		c.base = srv.URL + "/"
		ctx := context.Background()
		id, err := c.Create(ctx, "https://example.org/a.mp4", "hello")
		if err != nil || id != "789" {
			t.Fatal(id, err)
		}
		if id, err = c.Publish(ctx, id); err != nil || id != "999" {
			t.Fatal(id, err)
		}
		_, err = c.Status(ctx, "321")
		if err == nil || strings.Contains(fmt.Sprint(err, c, cfg.Redacted()), token) {
			t.Fatal("leak")
		}
		srv.Close()
	}
}
