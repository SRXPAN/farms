package pipeline

import (
	"context"
	"farms/internal/db"
	"farms/internal/research"
	"farms/internal/sanity"
	"strings"
	"testing"
	"time"
)

func TestResearchBeforeScoutAndWriter(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	store := openRegressStore(t, root)
	seedBrand(t, store, "brand_evidence", "en-US")
	topic, err := store.CreateTopic(ctx, "brand_evidence", "Misty Lantern", nil, regressNow)
	if err != nil {
		t.Fatal(err)
	}
	// Deliberately no runner, writer, API credentials or media. Reaching Scout or TTS fails this test.
	e := Engine{Store: store, Root: root, Now: func() time.Time { return regressNow }}
	e.Sanity, err = sanity.LoadDir("../../config")
	if err != nil {
		t.Fatal(err)
	}
	e.Config.TTSProvider = "edge"
	if g, err := e.evidence(ctx, topic, ""); err != nil || g.snapshot != nil {
		t.Fatal(g, err)
	}
	svc := researchService(e.Config, store, e.extractArticle)
	svc.Now = e.Now
	report, snap, err := ResearchTopic(ctx, svc, topic, "", &research.Settings{Kind: "news"}, 0, false)
	if err != nil || report.Ready || snap == nil {
		t.Fatal(report, err)
	}
	got, err := e.orderWithFootage(ctx, topic.ID, StoryOrder{Count: 1})
	if err == nil || !strings.Contains(err.Error(), "бракує підтверджених") || len(got.Created) != 0 {
		t.Fatal(got, err)
	}
	if err = store.SaveResearch(ctx, topic.ID, db.ResearchState{Revision: snap.Revision, Settings: "{"}); err != nil {
		t.Fatal(err)
	}
	if _, err = e.evidence(ctx, topic, ""); err == nil {
		t.Fatal("corrupt settings accepted")
	}
}
