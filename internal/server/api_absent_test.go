package server

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"farms/internal/db"
)

// A buyer could choose the browser for a channel, sign in and read «NEEDS_HUMAN»: Setup never brings that browser.
func TestInstalledProgramOffersOnlyWhatItHas(t *testing.T) {
	srv, store, _ := installedCopy(t)
	ctx, now := t.Context(), time.Now()
	brand, err := store.CreateBrand(ctx, db.Brand{Slug: "one", Name: "Перший", Niche: "tech", Language: "uk-UA", MarketCountry: "UA", TargetTimezone: "Europe/Kyiv"}, now)
	if err != nil {
		t.Fatal(err)
	}
	acc, err := store.CreateAccount(ctx, db.PlatformAccount{BrandID: brand.ID, Platform: "youtube", Handle: "@one"}, now)
	if err != nil {
		t.Fatal(err)
	}
	var info struct {
		Absent []string `json:"absent"`
	}
	res := do(t, srv.Handler(), "GET", "/api/info", nil, nil)
	if err := json.Unmarshal(res.Body.Bytes(), &info); err != nil {
		t.Fatal(err)
	}
	for _, part := range []string{"camoufox", "adb_android", "source_link"} {
		if !slices.Contains(info.Absent, part) {
			t.Error("the page does not know that", part, "is not here:", info.Absent)
		}
	}
	for _, call := range []struct {
		path string
		body map[string]any
	}{
		{"accounts/" + acc.ID + "/publisher", map[string]any{"publish_mode": "camoufox"}},
		{"accounts/" + acc.ID + "/publisher", map[string]any{"publish_mode": "adb_android", "device_id": "dev_1"}},
		{"accounts/" + acc.ID + "/login", map[string]any{}},
		{"sources", map[string]any{"url": "https://www.youtube.com/watch?v=dQw4w9WgXcQ"}},
		{"channels", map[string]any{"brand_id": brand.ID, "url": "https://www.youtube.com/@channel"}},
	} {
		res := do(t, srv.Handler(), "POST", "/api/"+call.path, call.body, nil)
		if res.Code != http.StatusConflict || !strings.Contains(res.Body.String(), "не входить до встановленої програми") {
			t.Error(call.path, call.body, res.Code, res.Body.String())
		}
	}
	if res := do(t, srv.Handler(), "POST", "/api/accounts/"+acc.ID+"/publisher", map[string]any{"publish_mode": "manual_outbox"}, nil); res.Code != http.StatusOK {
		t.Error("the way that works is closed too:", res.Code, res.Body.String())
	}
	if list, err := store.ListSources(ctx); err != nil || len(list) != 0 {
		t.Error("a video that nothing can download waits in the list:", list, err)
	}
}

func TestCheckoutKeepsEveryWay(t *testing.T) {
	srv, _, _ := newTestServer(t)
	if res := do(t, srv.Handler(), "GET", "/api/info", nil, nil); strings.Contains(res.Body.String(), `"absent":["`) {
		t.Error(res.Body.String())
	}
}
