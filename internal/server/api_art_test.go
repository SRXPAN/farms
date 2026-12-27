package server

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"farms/internal/artpack/testkit"
	"farms/internal/db"
	"farms/internal/monetize"
)

func TestArtLibrary(t *testing.T) {
	s, call, topic, _ := workbench(t)
	b, store, ctx := topic.BrandID, s.opts.Store, context.Background()
	pack, data := testkit.Bolt(t, s.opts.Root)
	const base = "/api/studio/art"
	path := base + "/import?brand=" + b
	call("POST", path, nil, 400)
	post := func(raw []byte) int {
		return do(t, s.Handler(), "POST", path, nil, func(r *http.Request) { r.Body = io.NopCloser(bytes.NewReader(raw)); r.ContentLength = int64(len(raw)) }).Code
	}
	raw := testkit.Archive(t, pack, data, "")
	done := make(chan int, 2)
	for range 2 {
		go func() { done <- post(raw) }()
	}
	for range 2 {
		if c := <-done; c != 200 {
			t.Fatal(c)
		}
	}
	if out := call("GET", base+"?brand="+b, nil, 200); strings.Count(out, pack.Key()) != 1 || !strings.Contains(out, "pending") {
		t.Fatal("not pending")
	}
	view := "/media/art/" + b + "/" + pack.Key() + "/head.png"
	call("GET", view, nil, 200)
	call("GET", "/media/art/other/"+pack.Key()+"/head.png", nil, 404)
	style := db.DefaultHostStyle()
	style.Mascot = "art_" + pack.Key()[:24]
	set := func(code int) {
		call("PUT", "/api/studio/host", map[string]any{"brand_id": b, "settings": style}, code)
	}
	set(409)
	grant := map[string]any{"kind": "own", "proof": "Fixture 07", "platforms": []string{"youtube"}}
	input := map[string]any{"brand_id": b, "key": pack.Key(), "version": 1, "grant": grant}
	decision := func(code int) { call("POST", base+"/decision", input, code) }
	pics := map[string]any{"brand_id": b, "topic_id": topic.ID, "key": pack.Key(), "files": []string{"example.png"}, "scenes": []int{1}}
	call("POST", base+"/pictures", pics, 409)
	grant["proof"] = "secret_token"
	decision(400)
	grant["proof"] = "Fixture 07"
	decision(200)
	decision(409)
	set(200)
	pics["files"] = []string{"head.png"}
	call("POST", base+"/pictures", pics, 400)
	a, err := store.ArtEdition(ctx, b, pack.Key())
	if err != nil || a.Allowed("tiktok") == nil || a.Allowed("youtube") != nil {
		t.Fatal(err, a.Status)
	}
	v, err := store.CreateStoryboard(ctx, topic, db.Storyboard{Preset: monetize.Short40, Script: fmt.Sprintf(`{"topic_id":%q}`, topic.ID)}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if err = store.PinArt(ctx, b, v.ID, a); err != nil {
		t.Fatal(err)
	}
	if err = store.CheckFootage(ctx, v.ID, "youtube"); err != nil {
		t.Fatal(err)
	}
	if store.CheckFootage(ctx, v.ID, "tiktok") == nil {
		t.Fatal("unauthorized destination")
	}
	sh, err := store.InsertUploadedTopicShot(ctx, db.TopicShot{TopicID: topic.ID, FilePath: "clip.mp4", DurationMs: 2000}, time.Now(), db.Picture{Name: "example.png", Key: a.Key, Scenes: []int{1}})
	if err != nil {
		t.Fatal(err)
	}
	links, err := store.Pictures(ctx, b, topic.ID)
	if err != nil || links[sh.ID].Key != a.Key {
		t.Fatal(err, links)
	}
	pics["files"] = []string{"example.png"}
	call("POST", base+"/pictures", pics, 200)
	pack.Name = "Changed"
	if post(testkit.Archive(t, pack, data, "")) != 409 {
		t.Fatal("revision collision")
	}
	pack.Revision++
	if post(testkit.Archive(t, pack, data, "")) != 200 {
		t.Fatal("new revision")
	}
	input["key"] = pack.Key()
	decision(200)
	style.Mascot = "art_" + pack.Key()[:24]
	set(200)
	if key, err := store.PinnedArt(ctx, b, v.ID); err != nil || key != a.Key {
		t.Fatal("changed a running project")
	}
	style.Mascot = a.Choice()
	set(200)
	input["key"] = a.Key
	input["version"] = 2
	input["grant"] = map[string]string{"kind": "denied"}
	decision(200)
	set(409)
	call("GET", view, nil, 404)
	if store.CheckFootage(ctx, v.ID, "youtube") == nil {
		t.Fatal("revoked host allowed")
	}
	if store.CheckDelivery(ctx, db.Delivery{VariantID: v.ID, Platform: "youtube"}, time.Now()) == nil {
		t.Fatal("an approval replaced the rights")
	}
	links, err = store.Pictures(ctx, b, topic.ID)
	if err != nil || links[sh.ID].Key != "" {
		t.Fatal(err, links)
	}
	style.Mascot = "auto"
	set(200)

}
