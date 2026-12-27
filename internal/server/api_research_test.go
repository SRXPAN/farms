package server

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestResearchAPI(t *testing.T) {
	_, call, topic, _ := workbench(t)
	get := "/api/research?brand_id=" + topic.BrandID + "&topic_id=" + topic.ID
	call("GET", get, nil, 200)
	call("GET", "/api/research?brand_id=other&topic_id="+topic.ID, nil, 404)
	post := func(cfg map[string]any, rev int, code int) string {
		return call("POST", "/api/research", map[string]any{"brand_id": topic.BrandID, "topic_id": topic.ID, "revision": rev, "settings": cfg}, code)
	}
	for _, raw := range []string{"http://127.0.0.1/", "https://user:pass@news.example/page", "https://example.org/a?token=not-a-secret", "https://[::1]/"} {
		post(map[string]any{"kind": "auto", "urls": []string{raw}}, 0, 400)
	}
	post(map[string]any{"kind": "invalid"}, 0, 400)
	post(map[string]any{"kind": "news", "days": 4000}, 0, 400)
	call("POST", "/api/research", map[string]any{"brand_id": "other", "topic_id": topic.ID, "settings": map[string]string{"kind": "news"}}, 404)
	check := func(body string, want bool) {
		var v struct {
			Revision int
			Report   struct {
				Ready   bool
				Version string
			}
		}
		if json.Unmarshal([]byte(body), &v) != nil || v.Revision < 1 || v.Report.Version == "" || v.Report.Ready != want || strings.Contains(body, "token=") {
			t.Fatal(body)
		}
	}
	check(post(map[string]any{"kind": "news"}, 0, 200), false)
	check(call("GET", get, nil, 200), false)
	post(map[string]any{"kind": "fiction"}, 0, 409)
	check(post(map[string]any{"kind": "fiction"}, 1, 200), true)
	call("POST", "/api/research/off", map[string]any{"brand_id": "other", "topic_id": topic.ID, "revision": 2}, 404)
	call("POST", "/api/research/off", map[string]any{"brand_id": topic.BrandID, "topic_id": topic.ID, "revision": 1}, 409)
	call("POST", "/api/research/off", map[string]any{"brand_id": topic.BrandID, "topic_id": topic.ID, "revision": 2}, 200)
	if body := call("GET", get, nil, 200); !strings.Contains(body, `"revision":0`) {
		t.Fatal(body)
	}
	check(call("POST", "/api/research", map[string]any{"brand_id": topic.BrandID, "topic_query": "Мандрівка кота", "settings": map[string]string{"kind": "fiction"}}, 200), true)
}
