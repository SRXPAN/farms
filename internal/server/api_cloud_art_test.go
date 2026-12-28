package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"farms/internal/cloudart"
	"farms/internal/cloudart/testkit"
)

// The whole order through the window: nothing is sent before a consent that repeats the numbers, and nothing twice.
func TestCloudArtOrder(t *testing.T) {
	fal := testkit.New()
	defer fal.Close()
	t.Setenv("FAL_API_URL", fal.URL)
	t.Setenv("FAL_API_KEY", "")
	s, call, topic, _ := workbench(t)
	brand, base, ctx := topic.BrandID, "/api/studio/art/orders", context.Background()
	bolt := filepath.Join("..", "..", "config", "mascots", "bolt")
	s.cloud.Cut = func(_ context.Context, o cloudart.Order, _ string, calls []cloudart.Call) ([2]int, map[string]cloudart.Fit, error) {
		dir, fits := cloudart.LayerDir(s.opts.Root, o.ID), map[string]cloudart.Fit{}
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return [2]int{}, nil, err
		}
		for _, name := range []string{"head", "body_idle", "eyes_open", "eyes_closed", "mouth_X", "mouth_D"} {
			raw, err := os.ReadFile(filepath.Join(bolt, name+".png"))
			if err = errors.Join(err, os.WriteFile(filepath.Join(dir, name+".png"), raw, 0o644)); err != nil {
				return [2]int{}, nil, err
			}
		}
		for _, c := range calls {
			fits[c.Part] = cloudart.Fit{OK: true}
		}
		return [2]int{320, 494}, fits, os.WriteFile(filepath.Join(dir, "look_base.jpg"), []byte("jpg"), 0o644)
	}
	read := func(raw string) (v cloudView) {
		t.Helper()
		if err := json.Unmarshal([]byte(raw), &v); err != nil {
			t.Fatal(err, raw)
		}
		return v
	}
	work := func() {
		t.Helper()
		for range 40 {
			if busy, _ := s.cloud.Tick(ctx); !busy {
				return
			}
		}
		t.Fatal("the work does not end")
	}

	draft := map[string]any{"brand_id": brand, "name": "Іскра", "look": "a small violet dragon"}
	call("POST", base, map[string]any{"brand_id": "other", "name": "Іскра", "look": "a small violet dragon"}, 404)
	call("POST", base, map[string]any{"brand_id": brand, "name": "<b>", "look": "a small violet dragon"}, 400)
	o := read(call("POST", base, draft, 200))
	one := base + "/" + o.ID
	if o.Connected || o.State != cloudart.Draft {
		t.Fatal(o)
	}
	wish := map[string]any{"stage": "trial", "count": 2}
	call("POST", one+"/quote", wish, 502) // no key
	t.Setenv("FAL_API_KEY", testkit.Key)

	// A picture of the owner stays here as a clean copy. It is sent only after a consent about the rights.
	raw, err := os.ReadFile(filepath.Join(bolt, "preview.png"))
	if err != nil {
		t.Fatal(err)
	}
	put := func(body []byte) int {
		return do(t, s.Handler(), "POST", one+"/reference", nil, func(r *http.Request) { r.Body, r.ContentLength = io.NopCloser(bytes.NewReader(body)), int64(len(body)) }).Code
	}
	if put([]byte("no picture")) != 400 || put(raw) != 200 {
		t.Fatal("reference")
	}
	o = read(call("GET", one, nil, 200))
	call("GET", "/media/art-order/"+o.ID+"/"+o.Refs[0]+".png", nil, 200)
	for _, bad := range []string{"factory.db", "..%2Ffactory.db", strings.Repeat("0", 64) + ".png", "look_none.jpg"} {
		call("GET", "/media/art-order/"+o.ID+"/"+bad, nil, 404)
	}
	draft["refs"] = []string{strings.Repeat("a", 64)}
	call("PUT", one, draft, 409)

	var q cloudart.Quote
	if err = json.Unmarshal([]byte(call("POST", one+"/quote", wish, 200)), &q); err != nil || q.Calls != 2 || q.Most <= 0 {
		t.Fatal(err, q)
	}
	wish["calls"], wish["micro"], wish["rights"] = q.Calls, q.Most-1, true
	call("POST", one+"/agree", wish, 409)
	wish["micro"], wish["rights"] = q.Most, false
	call("POST", one+"/agree", wish, 400)
	if fal.Taken() != 0 || fal.Uploads != 0 {
		t.Fatal("sent before the consent")
	}
	wish["rights"] = true
	call("POST", one+"/agree", wish, 200)
	call("POST", one+"/agree", wish, 409) // the second click
	call("DELETE", one, nil, 409)
	work()
	o = read(call("GET", one, nil, 200))
	if o.State != cloudart.Pick || o.Used != 2 || fal.Taken() != 2 || o.ClosedAt.IsZero() {
		t.Fatal(o.State, o.Used, fal.Taken())
	}
	call("POST", one+"/pick", map[string]any{"call": "call_other"}, 409)
	call("POST", one+"/pick", map[string]any{"call": o.Calls[1].ID}, 200)

	batch := map[string]any{"stage": "batch", "parts": []string{"eyes_closed", "mouth_D"}, "outfits": []string{}}
	call("POST", one+"/quote", map[string]any{"stage": "batch", "parts": []string{"../x"}}, 400)
	call("POST", one+"/quote", map[string]any{"stage": "batch", "parts": []string{"outfit_1"}, "outfits": []string{"<script>"}}, 400)
	fal.Set(func(f *testkit.Fal) { f.Price = 0.02 }) // the price has grown between the two windows
	if err = json.Unmarshal([]byte(call("POST", one+"/quote", batch, 200)), &q); err != nil {
		t.Fatal(err)
	}
	batch["calls"], batch["micro"] = q.Calls, q.Most
	fal.Set(func(f *testkit.Fal) { f.Price = 0.03 })
	call("POST", one+"/agree", batch, 409)
	fal.Set(func(f *testkit.Fal) { f.Price = 0.02 })
	call("POST", one+"/library", map[string]any{}, 409)
	call("POST", one+"/agree", batch, 200)
	work()
	o = read(call("GET", one, nil, 200))
	if o.State != cloudart.Review || o.Lack != "" || fal.Taken() != 4 || o.NeckY != 494 {
		t.Fatal(o.State, o.Lack, fal.Taken(), o.Note)
	}
	call("GET", "/media/art-order/"+o.ID+"/look_base.jpg", nil, 200)

	// The set waits in the library for the decision about the rights, a second one is the next revision.
	call("POST", one+"/library", map[string]any{}, 200)
	call("POST", one+"/library", map[string]any{}, 409)
	list := call("GET", "/api/studio/art?brand="+brand, nil, 200)
	if strings.Count(list, `"status":"pending"`) != 1 || !strings.Contains(list, "Іскра") {
		t.Fatal(list)
	}
	call("POST", one+"/neck", map[string]any{"neck": 20}, 400)
	call("POST", one+"/neck", map[string]any{"neck": 480}, 200)
	work()
	if o = read(call("GET", one, nil, 200)); o.State != cloudart.Review || o.Neck != 480 || fal.Taken() != 4 {
		t.Fatal(o.State, o.Neck, fal.Taken())
	}
	if text := call("GET", one, nil, 200) + call("GET", base+"?brand="+brand, nil, 200); strings.Contains(text, testkit.Key) || strings.Contains(text, s.opts.Root) {
		t.Fatal("a secret or a path in the answer")
	}
	call("DELETE", one, nil, 200)
	if _, err = os.Stat(cloudart.Dir(s.opts.Root, o.ID)); !os.IsNotExist(err) {
		t.Fatal("drafts stay after the order", err)
	}
	if !strings.Contains(call("GET", "/api/studio/art?brand="+brand, nil, 200), "Іскра") {
		t.Fatal("the edition has gone with the order")
	}
}

// The key goes with every request, so only this computer may take the place of the provider.
func TestCloudArtAddress(t *testing.T) {
	t.Setenv("FAL_API_KEY", testkit.Key)
	t.Setenv("FAL_API_URL", "http://192.0.2.7:9")
	s, _, _ := newTestServer(t)
	if key, _ := s.falNow(); key != "" {
		t.Fatal("the key is ready to leave")
	}
	t.Setenv("FAL_API_URL", "http://127.0.0.1:9")
	if key, address := s.falNow(); key == "" || address("https://queue.fal.run/a?b=1") != "http://127.0.0.1:9/queue.fal.run/a?b=1" {
		t.Fatal(key != "")
	}
}
