package server

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func seedMissionChannel(t *testing.T, srv *Server) {
	t.Helper()
	_, err := srv.opts.Store.Writer().Exec(`
INSERT INTO brands(id,slug,name,niche,language,market_country,target_timezone,created_at,updated_at)
 VALUES('b1','b1','Brand','tech','en-US','US','America/New_York','2027-01-01T00:00:00.000Z','2027-01-01T00:00:00.000Z');
INSERT INTO platform_accounts(id,brand_id,platform,handle,execution_mode,account_status,publish_mode,proxy_env_key,created_at,updated_at)
 VALUES('acc1','b1','youtube','@one','manual_outbox','ACTIVE','camoufox','PROXY_US_1','2027-01-01T00:00:00.000Z','2027-01-01T00:00:00.000Z')`)
	if err != nil {
		t.Fatal(err)
	}
}

func decodeBody(t *testing.T, raw []byte, v any) {
	t.Helper()
	if err := json.Unmarshal(raw, v); err != nil {
		t.Fatalf("%v: %s", err, raw)
	}
}

func TestMissionAPIRoundTrip(t *testing.T) {
	srv, _, _ := newTestServer(t)
	seedMissionChannel(t, srv)
	h := srv.Handler()

	rec := do(t, h, "GET", "/api/channels/acc1/passport", nil, nil)
	var page struct {
		Passport struct {
			ProxyKey string `json:"proxy_key"`
			Geo      string `json:"geo"`
			State    string `json:"state"`
			Mission  struct {
				Mission  string `json:"mission"`
				Priority int    `json:"priority"`
			} `json:"mission"`
		} `json:"passport"`
		Regions  []any `json:"regions"`
		Missions []any `json:"missions"`
	}
	decodeBody(t, rec.Body.Bytes(), &page)
	if rec.Code != 200 || page.Passport.ProxyKey != "PROXY_US_1" || page.Passport.Geo != "US" || page.Passport.Mission.Priority != 3 ||
		len(page.Regions) != 4 || len(page.Missions) != 4 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if rec = do(t, h, "GET", "/api/channels/nope/passport", nil, nil); rec.Code != http.StatusNotFound {
		t.Fatal(rec.Code, rec.Body)
	}

	rec = do(t, h, "PUT", "/api/channels/acc1/mission", map[string]any{"base_mission": "own_product"}, nil)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"priority":2`) {
		t.Fatal(rec.Code, rec.Body)
	}
	camp := map[string]any{"client_name": "Acme", "cta_text": "Try Acme", "every_n_videos": 3, "target_videos": 15}
	if rec = do(t, h, "POST", "/api/channels/acc1/campaign", camp, nil); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"mission":"client_order"`) {
		t.Fatal(rec.Code, rec.Body)
	}
	camp["target_videos"] = 20
	if rec = do(t, h, "PATCH", "/api/channels/acc1/campaign", camp, nil); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"target_videos":20`) {
		t.Fatal(rec.Code, rec.Body)
	}
	if rec = do(t, h, "GET", "/api/missions/queue", nil, nil); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"P1":0`) {
		t.Fatal(rec.Code, rec.Body)
	}
	if rec = do(t, h, "DELETE", "/api/channels/acc1/campaign", nil, nil); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"mission":"own_product"`) {
		t.Fatal(rec.Code, rec.Body)
	}

	rec = do(t, h, "POST", "/api/channels/acc1/ban-recovery", map[string]any{"action": "mark_banned", "reason": "strike"}, nil)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"state":"banned"`) {
		t.Fatal(rec.Code, rec.Body)
	}
	rec = do(t, h, "POST", "/api/channels/acc1/ban-recovery", map[string]any{"action": "recover", "new_proxy_key": "PROXY_US_2",
		"burn_old_proxy": true, "new_handle": "@two", "reset_warmup": true}, nil)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"burned_proxy":"PROXY_US_1"`) {
		t.Fatal(rec.Code, rec.Body)
	}
	rec = do(t, h, "GET", "/api/missions", nil, nil)
	var all struct {
		Channels []struct {
			Mission string `json:"mission"`
			State   string `json:"state"`
		} `json:"channels"`
		Proxies []struct {
			EnvKey string `json:"env_key"`
			Status string `json:"status"`
		} `json:"proxies"`
	}
	decodeBody(t, rec.Body.Bytes(), &all)
	if len(all.Channels) != 1 || all.Channels[0].Mission != "warmup" || all.Channels[0].State != "needs_login" ||
		len(all.Proxies) != 2 || all.Proxies[1].EnvKey != "PROXY_US_1" || all.Proxies[1].Status != "burned" {
		t.Fatalf("%s", rec.Body)
	}
	if rec = do(t, h, "PUT", "/api/proxies/PROXY_US_1", map[string]any{"status": "active"}, nil); rec.Code != 200 {
		t.Fatal(rec.Code, rec.Body)
	}
	if rec = do(t, h, "POST", "/api/channels/acc1/ban-recovery", map[string]any{"action": "delete"}, nil); rec.Code != 400 {
		t.Fatal(rec.Code, rec.Body)
	}
	if rec = do(t, h, "PUT", "/api/channels/acc1/mission", map[string]any{"base_mission": "growth"}, func(r *http.Request) {
		r.Header.Del("X-Factory-UI")
	}); rec.Code != http.StatusForbidden {
		t.Fatal("mutations need the UI header", rec.Code)
	}
}
