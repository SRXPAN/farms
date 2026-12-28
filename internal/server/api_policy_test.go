package server

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"farms/internal/config"
	"farms/internal/db"
	"farms/internal/monetize"
	"farms/internal/telegram"
)

func TestPolicyAPI(t *testing.T) {
	s, store, _ := newTestServer(t)
	h, ctx := s.Handler(), context.Background()
	send := func(method, path string, body any, want int) string {
		t.Helper()
		rec := do(t, h, method, path, body, nil)
		if rec.Code != want {
			t.Fatal(method, path, rec.Code, rec.Body.String())
		}
		return rec.Body.String()
	}
	form := map[string]any{"slug": "shop", "name": "Shop", "niche": "n", "language": "en-US", "market_country": "US", "cta_rotation_mode": "always"}
	send("POST", "/api/brands", form, 201)
	form["slug"], form["auto_approve"] = "legacy", true
	delete(form, "cta_rotation_mode")
	send("POST", "/api/brands", form, 201)
	form["slug"], form["target_duration_preset"] = "bad", "90s"
	send("POST", "/api/brands", form, 400)

	var brands []struct {
		ID, Slug string
		monetize.Policy
		CTASlot int `json:"cta_slot"`
	}
	if err := json.Unmarshal([]byte(send("GET", "/api/brands", nil, 200)), &brands); err != nil || len(brands) != 2 {
		t.Fatal(brands, err)
	}
	ids := map[string]string{}
	for _, b := range brands {
		ids[b.Slug] = b.ID
		want := monetize.Policy{Preset: monetize.Short40, CTA: monetize.CTAAlways, Approve: monetize.ApproveManual}
		if b.Slug == "legacy" {
			want.CTA, want.Approve = monetize.CTARatio, monetize.ApproveQC
		}
		if b.Policy != want {
			t.Fatal(b)
		}
	}

	topic, err := store.CreateTopic(ctx, ids["shop"], "GTA 6", nil, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	full := monetize.Policy{Preset: monetize.Rewards70, CTA: monetize.CTAOff, Approve: monetize.ApproveQC}
	send("PUT", "/api/brands/"+ids["shop"]+"/policy", full, 200)
	send("PUT", "/api/brands/"+ids["shop"]+"/policy", monetize.Policy{Preset: monetize.Short40}, 400)
	send("PUT", "/api/brands/missing/policy", full, 400)
	send("PUT", "/api/topics/"+topic.ID+"/policy", monetize.Policy{Preset: monetize.Short40}, 200)
	send("PUT", "/api/topics/"+topic.ID+"/policy", map[string]string{"preset": "x"}, 400)
	p, err := store.PolicyFor(ctx, ids["shop"], topic.ID)
	if err != nil || p.Preset != monetize.Short40 || p.CTA != monetize.CTAOff || p.Approve != monetize.ApproveQC {
		t.Fatal(p, err)
	}
	if body := send("GET", "/api/topics", nil, 200); !strings.Contains(body, `"target_duration_preset":"short_40s"`) || !strings.Contains(body, `"cta_rotation_mode":""`) {
		t.Fatal(body)
	}
	if rec := do(t, h, http.MethodPut, "/api/topics/"+topic.ID+"/policy", full, func(r *http.Request) { r.Header.Set("Origin", "http://evil.example") }); rec.Code != 403 {
		t.Fatal("cross-origin policy change accepted", rec.Code)
	}

	if err := store.SetAutoTopic(ctx, topic.ID, true, 1, 6); err != nil {
		t.Fatal(err)
	}
	var z zeroTouch
	read := func() {
		t.Helper()
		z = zeroTouch{}
		if err := json.Unmarshal([]byte(send("GET", "/api/zero-touch", nil, 200)), &z); err != nil {
			t.Fatal(err)
		}
	}
	if read(); z.Topics != 1 || z.HandsOff != 1 || z.NextDigest != "" {
		t.Fatalf("%+v", z)
	}
	s.bot = telegram.New("token", "77")
	s.digest.Live = func() (config.Digest, bool) { return config.Digest{Quiet: true, Hour: 21}, s.bot.Ready() }
	s.digest.Now = func() time.Time { return time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC) }
	if read(); z.NextDigest != db.FormatTime(time.Date(2026, 12, 15, 21, 0, 0, 0, time.UTC)) {
		t.Fatalf("%+v", z)
	}
	if text := s.command(ctx, "/digest", nil); !strings.Contains(text, "тем 1, без ручного схвалення 1") {
		t.Fatal(text)
	}
	if help := s.command(ctx, "/help", nil); !strings.Contains(help, "/digest") {
		t.Fatal(help)
	}
}

// A reboot during a render is repaired by the same worker that starts with the UI and the daemon.
func TestStartRecoversInterruptedWork(t *testing.T) {
	s, store, _ := newTestServer(t)
	ctx := context.Background()
	brand, err := store.CreateBrand(ctx, db.Brand{Name: "B", Slug: "crash", MarketCountry: "US", TargetTimezone: "UTC", Language: "en-US", Niche: "n"}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	topic, err := store.CreateTopic(ctx, brand.ID, "GTA 6", nil, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	v, err := store.CreateTopicVideo(ctx, topic, "", "{}", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := store.ClaimJob(ctx, db.TableVariants, v.ID, "MUTATED", "RENDERING", "dead", time.Now()); err != nil || !ok {
		t.Fatal(ok, err)
	}
	stop := s.startMaintenance(ctx)
	defer stop()
	for range 100 {
		if got, err := store.GetVariantView(ctx, v.ID); err == nil && got.Status == "MUTATED" {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("the interrupted render was not returned to the queue")
}
