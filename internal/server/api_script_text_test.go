package server

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"farms/internal/db"
	"farms/internal/monetize"
)

const bareScript = `{"topic_id":"%TOPIC%","genre":"games","angle_title":"Quiet escape","hook_summary":"How to lose a chase?","promise":"How do you lose a chase?",
"answer":"Break the line of sight and wait","hook_text":"Lose a chase without speed","caption_text":"How line of sight decides a chase in the city.",
"length":{"sec":40,"words":[20,60],"accept_words":[20,80],"scenes":[3,9],"by_content":true},"scenes":[
{"id":"s1","role":"mechanic","narration":"A chase in this city follows your last seen position, not your car.","stance":"opinion","mood":"calm","visual":"night street"},
{"id":"s2","role":"demo","narration":"Turn twice behind a building and watch the patrols circle an empty corner.","stance":"opinion","mood":"calm"},
{"id":"s3","role":"why","narration":"So break the line of sight, wait in the dark, and the chase simply ends.","stance":"opinion","mood":"calm"}]}`

func TestTextFirstOrders(t *testing.T) {
	s, request, topic, _ := workbench(t)
	ctx, store := context.Background(), s.opts.Store
	order := func(more map[string]any) map[string]any {
		body := map[string]any{"brand_id": topic.BrandID, "mode": "steps", "count": 1, "topic_query": "Fresh"}
		for k, v := range more {
			body[k] = v
		}
		return body
	}
	for _, bad := range []map[string]any{{"genre": "drama"}, {"genre": "news"}, {"duration_preset": "by_content"}, {"genre": "auto", "duration_preset": "long"}} {
		if msg := request("POST", "/api/videos/start", order(bad), 400); msg == "" {
			t.Fatal(bad)
		}
	}
	if list, err := store.ListTopics(ctx); err != nil || len(list) != 1 {
		t.Fatal("a refused genre left a topic behind", list, err)
	}
	var reply struct{ Topic db.Topic }
	if err := json.Unmarshal([]byte(request("POST", "/api/videos/start", order(map[string]any{"genre": "fun", "duration_preset": "by_content"}), 202)), &reply); err != nil {
		t.Fatal(err)
	}
	s.run.wait()
	// The genre of one order stays with the order.
	if got, err := store.GetTopic(ctx, reply.Topic.ID); err != nil || got.Genre != "auto" {
		t.Fatal(got.Genre, err)
	}
	request("POST", "/api/videos/start", map[string]any{"brand_id": topic.BrandID, "topic_id": topic.ID, "mode": "steps", "count": 1, "genre": "fun"}, 202)
	s.run.wait()
	if got, err := store.GetTopic(ctx, topic.ID); err != nil || got.Genre != "" {
		t.Fatal("one order changed an old topic", got.Genre, err)
	}
	request("PUT", "/api/topics/"+topic.ID, map[string]any{"genre": "minidoc"}, 400)
	if msg := request("PUT", "/api/topics/"+topic.ID, map[string]any{"genre": "games"}, 200); !strings.Contains(msg, `"genre":"games"`) {
		t.Fatal(msg)
	}
	request("PUT", "/api/topics/"+topic.ID, map[string]any{"genre": ""}, 200)
	request("POST", "/api/topics/"+topic.ID+"/generate", map[string]any{"count": 1, "draft": true, "genre": "drama"}, 400)
	var state scriptState
	if err := json.Unmarshal([]byte(request("GET", "/api/script/state", nil, 200)), &state); err != nil || len(state.Genres) != 11 || len(state.Genres[0].Steps) == 0 {
		t.Fatal(state.Genres, err)
	}
}

// A text without footage opens in every editor, keeps its last version and refuses a stale hand.
func TestTextWithoutFootageInTheStudio(t *testing.T) {
	s, request, topic, _ := workbench(t)
	ctx, store := context.Background(), s.opts.Store
	v, err := store.CreateStoryboard(ctx, topic, db.Storyboard{Script: strings.ReplaceAll(bareScript, "%TOPIC%", topic.ID), Preset: monetize.Short40, Hold: true, AngleTitle: "Quiet escape",
		Text: &db.ScriptText{OrderKey: "k", Review: `{"critic":"m"}`}}, time.Now().Add(-time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	read := func() storyView {
		t.Helper()
		var node struct{ Output struct{ Stories []storyView } }
		if err := json.Unmarshal([]byte(request("GET", "/api/studio/node?type=script&brand="+topic.BrandID, nil, 200)), &node); err != nil {
			t.Fatal(err)
		}
		for _, st := range node.Output.Stories {
			if st.VariantID == v.ID {
				return st
			}
		}
		t.Fatal("the draft is not shown")
		return storyView{}
	}
	st := read()
	if st.Text == nil || !st.Text.TextOnly || st.Text.Title != "Ігри" || st.Text.Scenes[0].Role != "Механіка" || st.Budget == nil || st.Budget.Words != [2]int{20, 60} || st.Scenes[0].Shot != "" || st.Seconds == 0 {
		t.Fatalf("%+v %+v", st, st.Text)
	}
	if msg := request("GET", "/api/variants/"+v.ID+"/storyboard", nil, 200); !strings.Contains(msg, `"text_only":true`) {
		t.Fatal(msg)
	}
	edit := func(revision string, more map[string]any, status int) {
		t.Helper()
		body := map[string]any{"variant_id": v.ID, "revision": revision, "scene_idx": 1, "narration": "", "shot_id": ""}
		for k, x := range more {
			body[k] = x
		}
		request("PUT", "/api/studio/script/scene", body, status)
	}
	edit("old", map[string]any{"narration": "Turn twice."}, 409)
	edit(st.Revision, map[string]any{"narration": "Turn twice behind a building, 3000 patrols circle an empty corner. Link in bio."}, 200)
	changed := read()
	if !changed.Text.Restore || !changed.Text.Blocked || changed.Revision == st.Revision {
		t.Fatalf("%+v", changed.Text)
	}
	request("POST", "/api/studio/script/restore", map[string]any{"variant_id": v.ID, "revision": st.Revision}, 409)
	request("POST", "/api/studio/script/restore", map[string]any{"variant_id": v.ID, "revision": changed.Revision}, 200)
	if back := read(); back.Scenes[1].Text != st.Scenes[1].Text || back.Text.Restore {
		t.Fatalf("%+v", back.Text)
	}
	request("POST", "/api/studio/script/restore", map[string]any{"variant_id": v.ID, "revision": read().Revision}, 400)
	edit(read().Revision, map[string]any{"stance": "question"}, 200)
	if got := read(); got.Text.Scenes[1].Stance != "question" || got.Scenes[1].Text != st.Scenes[1].Text {
		t.Fatalf("%+v", got.Text.Scenes)
	}
}
