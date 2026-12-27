package pipeline

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"farms/internal/db"
	"farms/internal/monetize"
	"farms/internal/rights"
	"farms/internal/staging"
	"farms/internal/verdict"
)

// again puts a finished video back in front of the quality check, as a restart after the montage does.
func (f *moneyFarm) again(t *testing.T, id string) {
	t.Helper()
	if _, err := f.Store.Writer().Exec("UPDATE variants SET status='RENDERED',qc_status='PENDING' WHERE id=?", id); err != nil {
		t.Fatal(err)
	}
	if err := f.processRenderedVariants(context.Background(), "boot"); err != nil {
		t.Fatal(err)
	}
}

// The picture and the sound are fine and the brand approves its usual videos itself. A video without a promise or
// without the right to its footage still goes to a person.
func TestFineFileWithoutPromiseOrRightsIsHeld(t *testing.T) {
	ctx := context.Background()
	for name, spoil := range map[string]func(*testing.T, *moneyFarm, string){
		"hook": func(t *testing.T, f *moneyFarm, id string) {
			if _, err := f.Store.Writer().Exec("UPDATE variants SET script_json=json_set(script_json,'$.hook_text',' ') WHERE id=?", id); err != nil {
				t.Fatal(err)
			}
		},
		"rights": func(t *testing.T, f *moneyFarm, _ string) {
			shots, err := f.Store.ListTopicShots(ctx, f.topic.ID)
			if err != nil {
				t.Fatal(err)
			}
			if err := f.Store.SetFootageGrant(ctx, shots[0].ID, &rights.Grant{Kind: rights.Denied}, regressNow); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := newMoneyFarm(t, func(string, int) string { return storyReply("Bridge tour", plainCaption, 7) })
			if _, err := f.Store.Writer().Exec("DELETE FROM platform_accounts"); err != nil {
				t.Fatal(err)
			}
			if err := f.Store.SetTopicPolicy(ctx, f.topic.ID, monetize.Policy{Preset: monetize.Short40}); err != nil {
				t.Fatal(err)
			}
			gen, _, err := f.generateAndRender(ctx, "boot", f.topic.ID, 1)
			if err != nil || len(gen.Created) != 1 {
				t.Fatal(gen, err)
			}
			id := gen.Created[0]
			if v, _ := f.Store.GetVariantView(ctx, id); v.Status != "READY" {
				t.Fatal("the good video is not ready", v.Status, v.QCReport)
			}
			spoil(t, f, id)
			f.again(t, id)
			v, err := f.Store.GetVariantView(ctx, id)
			if err != nil || v.Status != "REVIEW_BUFFER" || !strings.Contains(v.QCReport, `"`+name+`"`) {
				t.Fatalf("%s %s %v", v.Status, v.QCReport, err)
			}
		})
	}
}

// News are good for an hour. When the check runs in the evening the sources are read again: silence is an unknown,
// other facts stop the video, the same facts let it go.
func TestEvidenceExpiresBeforeTheCheck(t *testing.T) {
	for name, c := range map[string]struct {
		text, status, level string
		code                string
	}{
		"same facts":  {cityFacts, "READY", "", ""},
		"silence":     {"", "REVIEW_BUFFER", verdict.Unknown, "evidence_old"},
		"other hours": {strings.Replace(cityFacts, "09:00", "10:00", 1), "REVIEW_BUFFER", verdict.Block, "facts_changed"},
	} {
		t.Run(name, func(t *testing.T) {
			f := textFarm(t, newWriterMock())
			id := f.hosted(t, staging.Hosted)
			f.ownerAllows(t)
			if err := f.approve(t, id); err != nil {
				t.Fatal(err)
			}
			evening := regressNow.Add(3 * time.Hour)
			f.Now = func() time.Time { return evening }
			f.setArticle(t, c.text, evening)
			f.again(t, id)
			v, _, r := f.decided(t, id)
			if v.Status != c.status || c.level != "" && !slices.Contains(codes(r, c.level), c.code) {
				t.Fatalf("%s %+v", v.Status, r.Findings)
			}
		})
	}
}

// Without the picture model the shots are chosen by their tags. That is said aloud and is not a green light.
func TestTagsAloneNeverApprove(t *testing.T) {
	f := textFarm(t, newWriterMock())
	f.style(t, staging.Shots)
	yes, shots := true, bridges(20)
	for i := range shots {
		shots[i].look = db.ShotLook{Crop: &yes, Related: &yes}
	}
	f.library(t, shots...)
	id := f.held(t)
	f.ownerAllows(t)
	if err := f.approve(t, id); err != nil {
		t.Fatal(err)
	}
	v, d, r := f.decided(t, id)
	if v.Status != "REVIEW_BUFFER" || d.State != verdict.Unchecked || !slices.Contains(codes(r, verdict.Unknown), "only_tags") {
		t.Fatalf("%s %s %+v", v.Status, d.State, r.Findings)
	}
}
