package server

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"farms/internal/db"
)

func TestVideoStartAddsOneTopic(t *testing.T) {
	s, request, topic, _ := workbench(t)
	ctx, store := context.Background(), s.opts.Store
	order := func(more map[string]any) map[string]any {
		body := map[string]any{"brand_id": topic.BrandID, "mode": "steps", "count": 1}
		for k, v := range more {
			body[k] = v
		}
		return body
	}
	for _, bad := range []map[string]any{
		{}, {"topic_query": " "}, {"topic_query": "X", "mode": "both"}, {"topic_query": "X", "count": 0}, {"topic_query": "X", "count": 11},
		{"topic_query": "X", "duration_preset": "long"}, {"topic_query": "X", "story_angle": strings.Repeat("я", 601)},
		{"topic_query": "X", "brand_id": "brand_missing"}, {"topic_id": topic.ID, "brand_id": "brand_missing"},
	} {
		request("POST", "/api/videos/start", order(bad), 400)
	}
	request("POST", "/api/videos/start", order(map[string]any{"topic_id": "top_missing"}), 404)
	before, err := store.ListTopics(ctx)
	if err != nil || len(before) != 1 {
		t.Fatal("a refused launch must not add a topic", before, err)
	}
	type reply struct {
		Topic   db.Topic
		Created bool
		Run     runSnapshot
	}
	start := func(body map[string]any) (out reply) {
		t.Helper()
		if err := json.Unmarshal([]byte(request("POST", "/api/videos/start", body, 202)), &out); err != nil {
			t.Fatal(err)
		}
		s.run.wait() // the test farm has no footage: only the launch matters here
		return out
	}
	fresh := start(order(map[string]any{"topic_query": "Нова Тема", "story_angle": "3 секретні механіки", "count": 3}))
	if !fresh.Created || fresh.Topic.Query != "Нова Тема" || len(fresh.Topic.SearchModifiers) != 0 || fresh.Run.Kind != "Draft «Нова Тема»" {
		t.Fatalf("%+v", fresh)
	}
	again := start(order(map[string]any{"topic_query": "нова  тема", "mode": "auto"}))
	if again.Created || again.Topic.ID != fresh.Topic.ID || again.Run.Kind != "Make «Нова Тема»" {
		t.Fatalf("%+v", again)
	}
	if got := start(order(map[string]any{"topic_id": topic.ID, "duration_preset": "rewards_70s"})); got.Created || got.Topic.ID != topic.ID {
		t.Fatalf("%+v", got)
	}
	if list, err := store.ListTopics(ctx); err != nil || len(list) != 2 {
		t.Fatal(list, err)
	}

	// A busy farm refuses and adds nothing.
	s.run.mu.Lock()
	s.run.running = true
	s.run.mu.Unlock()
	request("POST", "/api/videos/start", order(map[string]any{"topic_query": "Зайнято"}), 409)
	s.run.mu.Lock()
	s.run.running = false
	s.run.mu.Unlock()
	if list, _ := store.ListTopics(ctx); len(list) != 2 {
		t.Fatal("a busy farm added a topic")
	}
}

func TestBrandWithoutCode(t *testing.T) {
	s, request, _, _ := workbench(t)
	body := map[string]any{"name": "Київ у кадрі", "niche": "Подорожі", "language": "uk-UA", "market_country": "UA", "target_timezone": "Europe/Kyiv"}
	create := func(status int) (b db.Brand) {
		t.Helper()
		_ = json.Unmarshal([]byte(request("POST", "/api/brands", body, status)), &b)
		return b
	}
	if b := create(201); b.Slug != "kyiv_u_kadri" {
		t.Fatalf("%+v", b)
	}
	body["custom_instruction"] = "Без жаргону"
	b := create(201)
	if b.Slug != "kyiv_u_kadri_2" {
		t.Fatalf("%+v", b)
	}
	if st, err := s.opts.Store.GetStudioBrand(context.Background(), b.ID); err != nil || st.CustomInstruction != "Без жаргону" {
		t.Fatal(st, err)
	}
	body["custom_instruction"] = strings.Repeat("я", 401)
	create(400)
	delete(body, "custom_instruction")
	body["slug"] = "own_code"
	if b := create(201); b.Slug != "own_code" {
		t.Fatalf("%+v", b)
	}
	body["target_timezone"] = "Kyiv"
	if msg := request("POST", "/api/brands", body, 400); !strings.Contains(msg, "Europe/Kyiv") || strings.Contains(msg, "unknown") {
		t.Fatal(msg)
	}
	body["target_timezone"] = "Europe/Kyiv"
	create(400) // a code given by hand is never changed silently
}
