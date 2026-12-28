package server

import (
	"farms/internal/db"
	"testing"
)

func TestProducerPlanAPI(t *testing.T) {
	_, call, topic, _ := workbench(t)
	path := "/api/brands/" + topic.BrandID + "/producer-plan"
	var v db.PlanView
	decodeBody(t, []byte(call("GET", path, nil, 200)), &v)
	if v.Current != nil {
		t.Fatal(v)
	}
	change := db.PlanChange{Action: "generate"}
	decodeBody(t, []byte(call("PUT", path, change, 200)), &v)
	if v.Current.Revision != 1 || v.Current.Blocked == "" || len(v.Current.Rows) > 0 {
		t.Fatal(v.Current)
	}
	call("PUT", path, change, 409)
	call("PUT", path, map[string]any{"rows": []string{"test"}}, 400)
	call("GET", "/api/brands/missing/producer-plan", nil, 404)
}

func TestProducerReviewAPI(t *testing.T) {
	_, call, topic, _ := workbench(t)
	base := "/api/brands/" + topic.BrandID + "/producer-"
	var report db.ProducerReview
	decodeBody(t, []byte(call("GET", base+"review", nil, 200)), &report)
	if len(report.Groups) != 0 || len(report.Ends) != 4 || report.Hours != 24 {
		t.Fatal(report)
	}
	for _, args := range []string{"hours=1", "metric=profit", "at=bad", "at=2999-01-01T00:00:00Z"} {
		call("GET", base+"review?"+args, nil, 400)
	}
	note := db.ProducerNote{TopicID: topic.ID, Rubric: "Science", Series: "Mars", Promise: "Explain ice", Rejected: []string{"No oxygen"}}
	call("PUT", base+"memory", note, 200)
	call("PUT", base+"memory", note, 409)
	call("PUT", "/api/brands/other/producer-memory", note, 404)
	var notes []db.TopicMemory
	decodeBody(t, []byte(call("GET", base+"memory", nil, 200)), &notes)
	if len(notes) != 1 || notes[0].Revision != 1 || notes[0].Series != "Mars" || notes[0].Rejected[0] != "No oxygen" {
		t.Fatal(notes)
	}
	note.Revision = 1
	note.Rejected = []string{"Bad", "  bad  "}
	call("PUT", base+"memory", note, 400)
}
