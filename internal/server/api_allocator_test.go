package server

import (
	"context"
	"encoding/json"
	"testing"

	"farms/internal/db"
)

func TestAllocationREST(t *testing.T) {
	t.Setenv("ALLOCATOR_MODE", "manual")
	s, request, _, a := workbench(t)
	const base = "/api/allocator/"
	channel := "/api/channels/" + a.ID + "/allocation"
	state := func(method, path string) allocationView {
		t.Helper()
		var v allocationView
		if err := json.Unmarshal([]byte(request(method, base+path, struct{}{}, 200)), &v); err != nil {
			t.Fatal(err)
		}
		if len(v.Pairs) != 8 || len(v.Regions) != 4 || len(v.Planned) != 4 || len(v.Channels) != 1 || len(v.Decisions) != 1 {
			t.Fatalf("invalid shape %+v", v)
		}
		return v
	}
	view := state("GET", "state")
	if view.Mode != "manual" || view.Regions[0].RegionCode != "US" || view.Planned[3].LengthUnit != "chars" || view.Channels[0].FormatSec != 40 || view.Pairs[0].ProfitScore != nil {
		t.Fatal(view)
	}
	request("PUT", base+"mode", map[string]string{"mode": "auto"}, 200)
	val := map[string]any{"enabled": true, "mode": "manual", "manual_weight_pct": 31, "min_daily_posts": 2, "max_daily_posts": 5,
		"default_tiktok_format": 40, "default_shorts_format": 70, "auto_replicate_from": []string{"UK"}}
	request("PUT", base+"regions/DE", val, 200)
	request("PUT", base+"regions/DE", map[string]any{"min_daily_posts": 3}, 200)
	v := state("POST", "preview")
	r := v.Regions[2]
	if v.Mode != "auto" || r.RegionCode != "DE" || r.Mode != "manual" || r.MinDailyPosts != 3 || r.ManualWeightPct != 31 || r.DefaultShortsFormat != 70 || len(r.AutoReplicateFrom) != 1 || r.AutoReplicateFrom[0] != "UK" || len(v.History) != 0 {
		t.Fatal(v)
	}

	// A stale preview cannot override the operator's next action.
	request("PUT", channel, map[string]any{"region_code": "DE", "allocation_mode": "manual", "lock_format_sec": 70, "lock_daily_limit": 4}, 200)
	request("POST", base+"apply", map[string]any{"decisions": v.Decisions}, 400)
	request("POST", base+"apply", struct{}{}, 200)
	v = state("GET", "state")
	if len(v.History) != 1 || !v.History[0].OverriddenByManual || v.History[0].NewLimit != 4 || v.History[0].FormatSec != 70 || v.History[0].Reason == "" {
		t.Fatal(v.History)
	}
	var node struct {
		Input struct {
			Allocation db.ChannelQuota `json:"allocation"`
		} `json:"input"`
	}
	if err := json.Unmarshal([]byte(request("GET", "/api/studio/node?type=channel&id="+a.ID, nil, 200)), &node); err != nil {
		t.Fatal(err)
	}
	if q := node.Input.Allocation; q.LockDailyLimit != 4 || q.FormatSec != 70 || q.RegionMode != "manual" || q.GlobalMode != "auto" || q.RegionCode != "DE" {
		t.Fatal(q)
	}

	request("PUT", channel, map[string]any{"allocation_mode": "auto", "lock_daily_limit": nil}, 200)
	q, err := s.opts.Store.GetChannelAllocation(context.Background(), a.ID)
	if err != nil || q.LockFormatSec != 70 || q.LockDailyLimit != 0 || q.AllocationMode != "auto" {
		t.Fatal(q, err)
	}
	request("PUT", channel, map[string]any{"lock_format_sec": 0}, 200)
	request("PUT", base+"mode", map[string]string{"mode": "manual"}, 200)
	if v := state("GET", "state"); v.Mode != "manual" || v.Channels[0].LockFormatSec != 0 || len(v.History) != 1 {
		t.Fatal(v)
	}
}

func TestAllocationRejectsInvalidSettings(t *testing.T) {
	t.Setenv("ALLOCATOR_MODE", "auto")
	_, request, _, a := workbench(t)
	const base = "/api/allocator/"
	channel := "/api/channels/" + a.ID + "/allocation"
	for _, body := range []map[string]any{
		{}, {"mode": "on"}, {"enabled": nil}, {"max_daily_posts": 2.5}, {"min_daily_posts": 7}, {"max_daily_posts": 21},
		{"default_tiktok_format": 60}, {"default_shorts_format": "40s"}, {"manual_weight_pct": 101},
		{"auto_replicate_from": []string{"DE", "DE"}}, {"auto_replicate_from": []string{"FR"}},
		{"auto_replicate_from": []string{"JP"}}, {"enabled": false, "sql": true},
	} {
		request("PUT", base+"regions/FR", body, 400)
	}
	request("PUT", base+"regions/JP", map[string]any{"enabled": true}, 404)
	request("PUT", base+"mode", map[string]string{"mode": "bogus"}, 400)
	request("POST", base+"preview", json.RawMessage("null"), 400)
	for _, body := range []map[string]any{
		{"region_code": "ES"}, {"allocation_mode": "automatic"}, {"lock_daily_limit": -1}, {"lock_format_sec": 65},
		{"allocation_mode": "manual", "region_code": "DE", "lock_daily_limit": 21}, {"account_id": "other"},
	} {
		request("PUT", channel, body, 400)
	}
	request("PUT", "/api/channels/missing/allocation", map[string]any{"lock_format_sec": 70}, 404)
	var v allocationView
	if err := json.Unmarshal([]byte(request("GET", base+"state", nil, 200)), &v); err != nil {
		t.Fatal(err)
	}
	if len(v.History) != 0 || !v.Regions[3].Enabled || v.Channels[0].RegionCode != "US" || v.Channels[0].LockDailyLimit != 0 {
		t.Fatal(v)
	}
}
