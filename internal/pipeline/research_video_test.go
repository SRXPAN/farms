package pipeline

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"farms/internal/db"
	"farms/internal/monetize"
	"farms/internal/research"
)

const cityFacts = "GTA 6 map tour in Lantern opens from 09:00 to 12:00 on the bridge. GTA 6 posters hang near the Lantern river park."

// evidenceFarm is a topic whose article is already in the local index: no network and no search.
func evidenceFarm(t *testing.T, kind, text string, reply func(prompt string, call int) string) *moneyFarm {
	t.Helper()
	t.Setenv("RESEARCH_PRIMARY", "city.example.org")
	f := newMoneyFarm(t, reply)
	ts := db.FormatTime(regressNow)
	for _, q := range []string{
		`INSERT INTO brand_feeds(id,brand_id,provider,target,created_at,updated_at) VALUES('feed','brand_en','hackernews','ai',?1,?1)`,
		`INSERT INTO feed_items(id,feed_id,brand_id,external_id,title,title_fp,url,created_at) VALUES('i','feed','brand_en','1','GTA 6 tour','fp','https://city.example.org/n',?1)`,
	} {
		if _, err := f.Store.Writer().Exec(q, ts); err != nil {
			t.Fatal(err)
		}
	}
	f.setArticle(t, text, regressNow)
	svc := researchService(f.Config, f.Store, nil)
	svc.Now = f.now
	r, _, err := ResearchTopic(context.Background(), svc, f.topic, "", &research.Settings{Kind: kind}, 0, false)
	if err != nil {
		t.Fatal(err)
	}
	if want := kind == "fiction" || text != ""; r.Ready != want {
		t.Fatalf("%+v", r)
	}
	return f
}

func (f *moneyFarm) setArticle(t *testing.T, text string, read time.Time) {
	t.Helper()
	if err := f.Store.UpsertArticleFact(context.Background(), db.ArticleFact{FeedItemID: "i", SourceURL: "https://city.example.org/n", Domain: "city.example.org",
		PublishedDate: regressNow.Format(time.DateOnly), ExtractedText: text, ExtractedAt: db.FormatTime(read)}, read); err != nil {
		t.Fatal(err)
	}
}

func angles(_ string, call int) string {
	return storyReply([]string{"Bridge tour", "Poster hunt", "River walk", "Morning crowd", "Quiet park", "Old map", "Second look"}[call%7], plainCaption, 7)
}

func TestFiveOrdersShareOneResearch(t *testing.T) {
	ctx := context.Background()
	f := evidenceFarm(t, "news", cityFacts, angles)
	for range 5 {
		if _, err := f.orderStories(ctx, f.topic.ID, 1, StoryOrder{Hold: true}); err != nil {
			t.Fatal(err)
		}
	}
	if st, _ := f.Store.ResearchState(ctx, f.topic.ID); st.Revision != 1 || len(f.prompts) != 5 {
		t.Fatal(st.Revision, len(f.prompts))
	}
	for _, p := range f.prompts {
		if !strings.Contains(p, "from 09:00 to 12:00") || strings.Contains(p, "common knowledge;") || strings.Contains(p, "titles of the newest footage") || strings.Contains(p, "city.example.org/n") {
			t.Fatal(p)
		}
	}
	list, err := f.Store.ListVariantViews(ctx, 10)
	if err != nil || len(list) != 5 {
		t.Fatal(len(list), err)
	}
	for _, v := range list {
		if r, _, err := videoEvidence(ctx, f.Store, v.ID); err != nil || r == nil || len(r.Usable()) != 2 {
			t.Fatal(v.ID, err)
		}
	}
	// The suggestion for one scene sees the same facts.
	v, _ := f.Store.GetVariantView(ctx, list[0].ID)
	_, _ = f.rewritePart(ctx, v, RewriteOrder{Part: "hook"})
	if last := f.prompts[len(f.prompts)-1]; !strings.Contains(last, "Rewrite exactly one part") || !strings.Contains(last, "from 09:00 to 12:00") {
		t.Fatal(last)
	}
}

// Zero calls of the writer and of the voice when the evidence is missing.
func TestNoEvidenceCostsNothing(t *testing.T) {
	f := evidenceFarm(t, "news", "", angles)
	gen, sum, err := f.generateAndRender(context.Background(), "boot", f.topic.ID, 1)
	if !errors.Is(err, errNoEvidence) || len(gen.Created) != 0 || sum.VariantsRendered != 0 || len(f.prompts) != 0 {
		t.Fatal(gen, sum, len(f.prompts), err)
	}
}

func TestResearchedVideoWaitsForReview(t *testing.T) {
	ctx := context.Background()
	f := evidenceFarm(t, "news", cityFacts, angles) // the brand approves its usual videos itself
	if err := f.Store.SetTopicPolicy(ctx, f.topic.ID, monetize.Policy{Preset: monetize.Short40}); err != nil {
		t.Fatal(err)
	}
	gen, sum, err := f.generateAndRender(ctx, "boot", f.topic.ID, 1)
	if err != nil || len(gen.Created) != 1 {
		t.Fatal(gen, sum, err)
	}
	if v, _ := f.Store.GetVariantView(ctx, gen.Created[0]); v.Status != "REVIEW_BUFFER" || v.PubID != "" {
		t.Fatal(v.Status, v.PubID)
	}
}

// A news draft may wait for its author longer than its evidence lives.
func TestOutdatedDraftIsCheckedAgain(t *testing.T) {
	ctx := context.Background()
	for name, c := range map[string]struct {
		text string
		want error
	}{
		"same facts":  {cityFacts, nil},
		"more facts":  {cityFacts + " GTA 6 fans in Lantern get a free printed map at the gate.", nil},
		"other hours": {strings.Replace(cityFacts, "09:00", "10:00", 1), errNewFacts},
		"no article":  {"", errNoEvidence},
	} {
		t.Run(name, func(t *testing.T) {
			f := evidenceFarm(t, "news", cityFacts, angles)
			gen, err := f.orderStories(ctx, f.topic.ID, 1, StoryOrder{Hold: true})
			if err != nil {
				t.Fatal(err)
			}
			id := gen.Created[0]
			later := regressNow.Add(3 * time.Hour)
			f.Now = func() time.Time { return later }
			f.setArticle(t, c.text, later)
			editor, err := OpenStory(ctx, f.Store, id)
			if err != nil {
				t.Fatal(err)
			}
			plan, err := editor.Prepare(f.Root, editor.Edit)
			if err != nil {
				t.Fatal(err)
			}
			_, err = f.renderEdit(ctx, "boot", plan)
			v, _ := f.Store.GetVariantView(ctx, id)
			if c.want != nil {
				if !errors.Is(err, c.want) || v.Status != "MUTATED" || !v.StoryboardHold || v.TTSDurationSec != nil {
					t.Fatal(err, v.Status, v.StoryboardHold)
				}
				return
			}
			if err != nil || v.Status != "REVIEW_BUFFER" {
				t.Fatal(err, v.Status)
			}
			if r, _, err := videoEvidence(ctx, f.Store, id); err != nil || r.AsOf != db.FormatTime(later) {
				t.Fatal(r, err)
			}
		})
	}
}

func TestInventedStorySaysSo(t *testing.T) {
	ctx := context.Background()
	f := evidenceFarm(t, "fiction", "", func(prompt string, call int) string {
		story := storyReply("Invented city", plainCaption, 7)
		if call == 1 { // the model forgot the mark and is sent back
			return story
		}
		return strings.Replace(story, storyScene16, "This fictional story "+storyScene16, 1)
	})
	gen, err := f.orderStories(ctx, f.topic.ID, 1, StoryOrder{Hold: true})
	if err != nil || len(f.prompts) != 2 || !strings.Contains(f.prompts[0], "FICTION") {
		t.Fatal(err, len(f.prompts))
	}
	v, _ := f.Store.GetVariantView(ctx, gen.Created[0])
	var sb topicStoryboard
	if err := json.Unmarshal([]byte(v.ScriptJSON), &sb); err != nil || !strings.HasPrefix(sb.CaptionText, "Fictional story. ") || !research.SaysFiction(sb.Scenes[0].Narration) {
		t.Fatal(sb.CaptionText, err)
	}
	editor, err := OpenStory(ctx, f.Store, v.ID)
	if err != nil {
		t.Fatal(err)
	}
	edit := editor.Edit
	edit.Caption = plainCaption
	if _, err := editor.Prepare(f.Root, edit); !errors.Is(err, errNoMark) {
		t.Fatal("the mark was removed by hand", err)
	}
}
