package server

import (
	"testing"

	"farms/internal/db"
)

func TestProducerGoalAPI(t *testing.T) {
	_, call, topic, account := workbench(t)
	path := "/api/brands/" + topic.BrandID + "/producer-goal"
	var v db.GoalView
	decodeBody(t, []byte(call("GET", path, nil, 200)), &v)
	if v.Revision != 0 || v.Goal.Enabled || len(v.Channels) != 1 {
		t.Fatal(v)
	}
	v.Goal.Channels = []string{account.ID}
	v.Goal.Enabled = true
	change := db.GoalChange{Goal: &v.Goal}
	call("PUT", path, change, 200)
	call("PUT", path, change, 409)
	call("PUT", path, map[string]any{"revision": 1, "restore": 1}, 400)
	call("PUT", path, map[string]any{"revision": 1, "unused": true}, 400)
	call("GET", "/api/brands/absent/producer-goal", nil, 404)
	decodeBody(t, []byte(call("GET", path, nil, 200)), &v)
	if v.Revision != 1 || !v.Goal.Enabled {
		t.Fatal(v)
	}
}
