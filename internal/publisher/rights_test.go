package publisher

import (
	"context"
	"strings"
	"testing"

	"farms/internal/db"
	"farms/internal/rights"
)

// The rights are read again right before an upload: a permission may have been withdrawn after the render.
func TestWithdrawnRightsStopAnUpload(t *testing.T) {
	ctx := context.Background()
	s, account, pub := fixture(t, "youtube")
	var brand, variant string
	if err := s.Store.Reader().QueryRow("SELECT v.brand_id,v.id FROM publications p JOIN variants v ON v.id=p.variant_id WHERE p.id=?", pub).Scan(&brand, &variant); err != nil {
		t.Fatal(err)
	}
	topic, err := s.Store.CreateTopic(ctx, brand, "Bridge", nil, s.now())
	if err != nil {
		t.Fatal(err)
	}
	shots, err := s.Store.InsertTopicShots(ctx, topic.ID, []db.TopicShot{{FilePath: "a.mp4", DurationMs: 3000, SourceURL: "https://youtu.be/tour1234567", SourceTitle: "Tour"}}, s.now())
	if err != nil {
		t.Fatal(err)
	}
	script := `{"shot_ids":["` + shots[0].ID + `"],"scenes":[{"pick":{"state":"ok"}}]}`
	if _, err := s.Store.Writer().Exec("UPDATE variants SET recipe_id='topic_autopilot',script_json=? WHERE id=?", script, variant); err != nil {
		t.Fatal(err)
	}
	calls := 0
	s.execute = func(ctx context.Context, _ string, q request) (outcome, error) {
		calls++
		return outcome{state: "PUBLISHED", link: "https://www.youtube.com/shorts/dQw4w9WgXcQ"}, q.commit(ctx)
	}
	if err := s.Store.SetFootageGrant(ctx, shots[0].ID, &rights.Grant{Kind: rights.Denied}, s.now()); err != nil {
		t.Fatal(err)
	}
	r, err := s.Run(ctx, Options{Account: account, Visibility: "public"})
	if err == nil || !strings.Contains(err.Error(), "відкликано") || calls != 0 || r.Published != 0 || r.Blocked != 1 {
		t.Fatalf("%+v %v calls=%d", r, err, calls)
	}
	if err := s.Store.SetFootageGrant(ctx, shots[0].ID, &rights.Grant{Kind: rights.Own}, s.now()); err != nil {
		t.Fatal(err)
	}
	if err := s.rights(ctx, db.PublicationDetail{Publication: db.Publication{VariantID: variant, Platform: "youtube"}}); err != nil {
		t.Fatal(err)
	}
	if err := s.Store.SetFootageGrant(ctx, shots[0].ID, nil, s.now()); err != nil {
		t.Fatal(err)
	}
	if err := s.rights(ctx, db.PublicationDetail{Publication: db.Publication{VariantID: variant, Platform: "youtube"}}); err == nil || !strings.Contains(err.Error(), "Tour") {
		t.Fatal("unknown rights of a matched video", err)
	}
}
