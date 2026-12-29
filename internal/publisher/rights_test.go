package publisher

import (
	"context"
	"os"
	"path/filepath"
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

// An upload takes minutes. What is on the disk and what a person allowed are read once more right before the button.
func TestTheButtonIsNotPressedForAnotherFile(t *testing.T) {
	ctx := context.Background()
	for name, change := range map[string]func(t *testing.T, s Service){
		"nothing changes": func(*testing.T, Service) {},
		"another file": func(t *testing.T, s Service) {
			if err := os.WriteFile(filepath.Join(s.Root, "temp", "video.mp4"), []byte("tesT"), 0o600); err != nil {
				t.Fatal(err)
			}
		},
		"the file is gone": func(t *testing.T, s Service) {
			if err := os.Remove(filepath.Join(s.Root, "temp", "video.mp4")); err != nil {
				t.Fatal(err)
			}
		},
	} {
		s, account, pub := fixture(t, "youtube")
		sum := db.FileSHA256(filepath.Join(s.Root, "temp", "video.mp4"))
		if _, err := s.Store.Writer().Exec("UPDATE variants SET qc_status='PASSED',qc_report=json_object('video_sha256',?)", sum); err != nil {
			t.Fatal(err)
		}
		var refused error
		s.execute = func(ctx context.Context, _ string, q request) (outcome, error) {
			change(t, s)
			if refused = q.commit(ctx); refused != nil {
				return outcome{state: "ACTION_REQUIRED", code: "UPLOAD_FAILED"}, refused
			}
			return outcome{state: "PUBLISHED", link: "https://www.youtube.com/shorts/dQw4w9WgXcQ"}, nil
		}
		r, err := s.Run(ctx, Options{Account: account, Visibility: "public"})
		var commit int
		if err := s.Store.Reader().QueryRow("SELECT commit_point_reached FROM publications WHERE id=?", pub).Scan(&commit); err != nil {
			t.Fatal(err)
		}
		if name == "nothing changes" {
			if err != nil || refused != nil || r.Published != 1 || commit != 1 {
				t.Errorf("%s: %+v %v %v", name, r, err, refused)
			}
		} else if refused == nil || r.Published != 0 || commit != 0 {
			t.Errorf("%s: the button was pressed: %+v %v", name, r, err)
		}
	}
}
