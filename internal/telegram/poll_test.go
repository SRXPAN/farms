package telegram

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// Exercise the actual getUpdates -> allowlist -> command -> sendMessage loop.
func TestPollingOffsetAndAllowlist(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	replies := make(chan string, 4)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/getUpdates") {
			var p struct{ Offset, Timeout int }
			if json.NewDecoder(r.Body).Decode(&p) != nil || p.Timeout != 25 {
				t.Error("bad poll")
			}
			if p.Offset == 0 {
				fmt.Fprint(w, `{"ok":true,"result":[
 {"update_id":10,"message":{"chat":{"id":12},"from":{"id":12},"text":"/approve bad"}},
 {"update_id":11,"callback_query":{"from":{"id":12},"data":"reject bad","message":{"chat":{"id":12}}}},
 {"update_id":12,"message":{"chat":{"id":77},"from":{"id":77},"text":"/status"}},
 {"update_id":13,"message":{"chat":{"id":77},"from":{"id":77},"text":"/approve var_test"}}]}`)
			} else {
				if p.Offset != 14 {
					t.Errorf("offset %d", p.Offset)
				}
				cancel()
			}
			return
		}
		if !strings.HasSuffix(r.URL.Path, "/sendMessage") {
			t.Error("unexpected request")
		}
		var p struct{ Text string }
		if json.NewDecoder(r.Body).Decode(&p) != nil {
			t.Error("bad reply")
		}
		select {
		case replies <- p.Text:
		default:
			t.Error("too many replies")
		}
		fmt.Fprint(w, `{"ok":true,"result":{}}`)
	}))
	defer srv.Close()
	b := New("test-token", "77")
	b.base = srv.URL
	b.Poll(ctx, func(_ context.Context, cmd string, args []string) string {
		return strings.Join(append([]string{cmd}, args...), " ")
	})
	if ctx.Err() != context.Canceled || len(replies) != 2 || <-replies != "/status" || <-replies != "/approve var_test" {
		t.Fatal("unexpected command delivery")
	}
}
