package server

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"farms/internal/db"
)

// One draft is one draft everywhere, and a row without a text is not a draft.
func TestScriptStateAgreesWithTheStudio(t *testing.T) {
	srv, store, root := newTestServer(t)
	h, ctx, now := srv.Handler(), context.Background(), time.Now()
	id := seedVariantWithVideo(t, store, root+"/a.mp4")
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := store.Writer().Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	brand := "brand_b"
	exec(`UPDATE sources SET status='CLIPPED',title='First look'`)
	exec(`UPDATE source_clips SET status='READY',clip_path='x.mp4'`)
	exec(`UPDATE brands SET cta_text='Follow for more'`)
	topic, err := store.CreateTopic(ctx, brand, "GTA 6", nil, now)
	if err != nil {
		t.Fatal(err)
	}
	read := func(path string, into any) {
		t.Helper()
		if rec := do(t, h, "GET", path, nil, nil); rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), into) != nil {
			t.Fatal(path, rec.Code, rec.Body)
		}
	}
	label := func() string {
		_, byBrand, err := srv.canvasVideos(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		return byBrand[brand].Title + " · " + byBrand[brand].Label
	}

	exec(`UPDATE variants SET status='PENDING',video_path=NULL,script_json='{}'`)
	var st scriptState
	read("/api/script/state", &st)
	if st.Active != nil || st.Brands[brand].DraftsCount != 0 || st.Brands[brand].Last != nil || label() != "First look · Чекає сценарію" {
		t.Fatalf("%+v %s", st, label())
	}

	exec(`UPDATE variants SET status='MUTATING',locked_at=?`, db.FormatTime(now))
	read("/api/script/state", &st)
	if st.Active == nil || st.Active.Title != "First look" || st.Active.Label != "Написання сценарію" || st.Active.Progress != nil {
		t.Fatalf("%+v", st.Active)
	}
	exec(`UPDATE variants SET locked_at=?`, db.FormatTime(now.Add(-2*time.Hour)))
	st = scriptState{}
	if read("/api/script/state", &st); st.Active != nil {
		t.Fatal("a dead claim is shown as work")
	}

	exec(`UPDATE variants SET status='MUTATED',storyboard_hold=1,locked_at=NULL,script_json='{"hook_text":"Look at this","caption_text":"c"}'`)
	read("/api/script/state", &st)
	if b := st.Brands[brand]; b.DraftsCount != 1 || b.Drafts[0].Hook != "Look at this" || b.Drafts[0].SourceType != "donor" || b.Drafts[0].Sec != 20 || b.Last == nil || b.FormatSec != 40 {
		t.Fatalf("%+v", b)
	}
	if label() != "Look at this · Чернетка" {
		t.Fatal(label())
	}

	var node struct {
		Input struct {
			Topics []scriptTopic `json:"topics"`
			Donors []struct {
				FreeClips int `json:"free_clips"`
			} `json:"donors"`
			Offer scriptOffer `json:"offer"`
			Slot  *scriptSlot `json:"next_slot"`
		} `json:"input"`
		Output struct {
			Count   int         `json:"drafts_count"`
			Stories []storyView `json:"stories"`
		} `json:"output"`
	}
	read("/api/studio/node?type=script&brand="+brand, &node)
	if node.Output.Count != 1 || len(node.Output.Stories) != 1 || node.Output.Stories[0].Revision == "" || node.Output.Stories[0].Fragment == nil ||
		len(node.Input.Topics) != 1 || node.Input.Topics[0].ID != topic.ID || len(node.Input.Donors) != 1 || node.Input.Donors[0].FreeClips != 0 ||
		node.Input.Offer.Connected || node.Input.Offer.Text != "Follow for more" || node.Input.Slot != nil {
		t.Fatalf("%+v", node)
	}

	// A lock of the channel is named as the reason, never guessed.
	account, err := store.CreateAccount(ctx, db.PlatformAccount{BrandID: brand, Platform: "youtube", Handle: "@b", ExecutionMode: "manual_outbox", MaxPostsPerDay: 2}, now)
	if err != nil {
		t.Fatal(err)
	}
	exec(`UPDATE platform_accounts SET region_code='US',format_sec=40,allocation_mode='auto'`)
	read("/api/studio/node?type=script&brand="+brand, &node)
	if node.Input.Slot == nil || node.Input.Slot.Sec != 40 || node.Input.Slot.Reason != "geo" {
		t.Fatalf("%+v", node.Input.Slot)
	}
	exec(`UPDATE platform_accounts SET lock_format_sec=70 WHERE id=?`, account.ID)
	read("/api/studio/node?type=script&brand="+brand, &node)
	if node.Input.Slot.Sec != 70 || node.Input.Slot.Reason != "lock" {
		t.Fatalf("%+v", node.Input.Slot)
	}

	// An offer of the bio page never reaches a video, and the studio says so.
	if _, err := store.AddBrandOffer(ctx, db.BrandOffer{BrandID: brand, Title: "Shop", URL: "https://www.example.com/x", Active: true}, now); err != nil {
		t.Fatal(err)
	}
	read("/api/studio/node?type=script&brand="+brand, &node)
	if o := node.Input.Offer; !o.Connected || o.InVideo || o.Title != "Shop" || o.Host != "example.com" {
		t.Fatalf("%+v", o)
	}

	revision := node.Output.Stories[0].Revision
	for _, c := range []struct {
		method, path string
		body         map[string]any
		code         int
	}{
		{"POST", "/api/sources/" + st.Brands[brand].Drafts[0].SourceID + "/draft", map[string]any{"brand_id": brand}, http.StatusConflict},
		{"POST", "/api/sources/src_missing/draft", map[string]any{"brand_id": brand}, http.StatusNotFound},
		{"PUT", "/api/studio/script/hook", map[string]any{"variant_id": id, "revision": "old", "hook_text": "New"}, http.StatusConflict},
		{"PUT", "/api/studio/script/hook", map[string]any{"variant_id": id, "revision": revision, "hook_text": " "}, http.StatusBadRequest},
		{"POST", "/api/studio/script/approve", map[string]any{"variant_id": id, "revision": "old"}, http.StatusConflict},
		{"POST", "/api/studio/script/approve", map[string]any{"variant_id": id, "revision": ""}, http.StatusConflict},
		{"POST", "/api/studio/script/rewrite", map[string]any{"variant_id": "../x"}, http.StatusBadRequest},
	} {
		if rec := do(t, h, c.method, c.path, c.body, nil); rec.Code != c.code {
			t.Errorf("%s %v: %d %s", c.path, c.body, rec.Code, rec.Body)
		}
	}
}
