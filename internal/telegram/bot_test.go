package telegram

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestAllowlistAndCommands(t *testing.T) {
	ctx := context.Background()
	var calls, acks, sends atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/getMe"):
			fmt.Fprint(w, `{"ok":true,"result":{}}`)
			return
		case strings.HasSuffix(r.URL.Path, "/answerCallbackQuery"):
			acks.Add(1)
		case strings.HasSuffix(r.URL.Path, "/sendMessage"):
			var p struct {
				Chat int64 `json:"chat_id"`
				Text string
			}
			if json.NewDecoder(r.Body).Decode(&p) != nil || p.Chat != 77 || strings.Contains(p.Text, "secret") {
				t.Error("wrong recipient or leaked token")
			}
			sends.Add(1)
		default:
			t.Error("unknown endpoint")
		}
		fmt.Fprint(w, `{"ok":true,"result":true}`)
	}))
	defer srv.Close()
	b := New("secret", "77")
	b.base = srv.URL
	if err := b.Check(ctx); err != nil {
		t.Fatal(err)
	}
	for _, raw := range []string{
		`{"message":{"chat":{"id":8},"from":{"id":8},"text":"/status"}}`,
		`{"callback_query":{"from":{"id":8},"message":{"chat":{"id":8}},"data":"approve var1"}}`,
		`{"message":{"chat":{"id":77},"from":{"id":999},"text":"/status"}}`,
		`{"callback_query":{"from":{"id":999},"message":{"chat":{"id":77}},"data":"approve var1"}}`,
		`{"message":{"chat":{"id":77},"from":{"id":77},"text":"/status"}}`,
		`{"message":{"chat":{"id":77},"from":{"id":77},"text":"/approve var1"}}`,
		`{"callback_query":{"from":{"id":77},"message":{"chat":{"id":77}},"data":"approve var1"}}`,
	} {
		var u update
		if err := json.Unmarshal([]byte(raw), &u); err != nil {
			t.Fatal(err)
		}
		b.handle(ctx, u, func(_ context.Context, cmd string, args []string) string {
			calls.Add(1)
			if cmd != "/status" && (cmd != "/approve" || len(args) != 1 || args[0] != "var1") {
				t.Fatal(cmd, args)
			}
			return "ok secret"
		})
	}
	b.Notify(ctx, "disk", "low", "")
	b.Notify(ctx, "disk", "low", "")
	if calls.Load() != 3 || sends.Load() != 4 || acks.Load() != 1 {
		t.Fatalf("calls=%d sent=%d acks=%d", calls.Load(), sends.Load(), acks.Load())
	}
	srv.Close()
	if err := b.Check(ctx); err == nil || strings.Contains(err.Error(), "secret") {
		t.Fatal("HTTP error leaked token")
	}
	if New("", "77") != nil || New("x", "") != nil || New("x", "0") != nil {
		t.Fatal("incomplete credentials enabled bot")
	}
}
