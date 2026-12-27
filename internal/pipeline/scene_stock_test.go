package pipeline

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"farms/internal/monetize"
	"farms/internal/rights"
)

// Twenty shots, 56.5 s of them permitted and 35.2 s never shown, against a video of 71 s.
func TestShortageOfTwentyShots(t *testing.T) {
	ctx := context.Background()
	f := textFarm(t, newWriterMock())
	var clips []clip
	for i := range 20 {
		c := clip{name: fmt.Sprintf("s%02d", i), ms: 3000, tags: []string{"city", "bridge"}}
		switch {
		case i < 10:
			c.ms = 3520 // 35.2 s nobody has seen
		case i < 17:
			c.ms, c.used = 3000, 1
		case i == 17:
			c.ms, c.used = 300, 1 // 21.3 s shown before
		default:
			c.page = "https://youtu.be/unknown" // not material until somebody settles its rights
		}
		clips = append(clips, c)
	}
	f.library(t, clips...)
	if err := f.Store.SetTopicPolicy(ctx, f.topic.ID, monetize.Policy{Preset: monetize.Rewards70}); err != nil {
		t.Fatal(err)
	}
	topic, err := f.Store.GetTopic(ctx, f.topic.ID)
	if err != nil {
		t.Fatal(err)
	}
	r, err := ReadFootage(ctx, f.Store, f.Root, topic)
	if err != nil || r.Clean != 56.5 || r.Fresh != 35.2 || r.Shots != 18 {
		t.Fatalf("%+v %v", r, err)
	}
	if len(r.Blocked) != 1 || r.Blocked[0].Shots != 2 || r.Blocked[0].Sec != 6 || r.Blocked[0].Rights.Allowed {
		t.Fatalf("%+v", r.Blocked)
	}
	want := float64(monetize.PresetFor(monetize.Rewards70).TargetSec)
	if r.Target != want || r.ShortClean != max(0, want-56.5) {
		t.Fatalf("%+v", r.Stock)
	}
}

// The library lasts for some scenes only: exactly those are searched for, and nothing is shown twice.
func TestSearchFillsOnlyTheGaps(t *testing.T) {
	ctx := context.Background()
	m := newWriterMock()
	m.script = func(int) string {
		s := bridgeScenes()
		s[4]["visual"], s[4]["need"] = "a crowd waiting in a queue", part{"kind": "illustration", "objects": []string{"crowd"}, "action": "waiting", "similar": true}
		return scriptReply(s)
	}
	m.vision = func(p string) string { return cleanShots(p, "crowd", "people") }
	f := textFarm(t, m)
	f.library(t, bridges(12)...)
	id := f.held(t)
	if err := f.approve(t, id); err != nil {
		t.Fatal(err)
	}
	v, sb := f.board(t, id)
	asked := f.searches(t)
	if v.Status != "REVIEW_BUFFER" || len(asked) != 1 || fmt.Sprint(asked[0]["targets"]) != "[crowd waiting]" {
		t.Fatal(v.Status, asked)
	}
	if !strings.Contains(m.seen["vision"], `"a crowd waiting in a queue"`) {
		t.Fatal("Vision does not know what was looked for")
	}
	seen := map[string]bool{}
	for _, sc := range sb.Scenes {
		for _, shot := range append([]string{sc.Pick.Shot}, sc.Pick.Spare...) {
			if seen[shot] {
				t.Fatal("one shot in two scenes")
			}
			seen[shot] = true
		}
	}
	credits, err := f.Store.FootageCredits(ctx, id)
	if err != nil || !slices.Equal(credits, []string{"Olena K., Old bridge, CC BY"}) {
		t.Fatal(credits, err)
	}
	// Another search for the same scene brings alternatives and changes nothing in the finished video.
	if n, err := f.findShots(ctx, id, StoryRevision(v), 5); err != nil || n == 0 {
		t.Fatal(n, err)
	}
	if after, _ := f.board(t, id); after.Status != "REVIEW_BUFFER" || after.ScriptJSON != v.ScriptJSON {
		t.Fatal("a search replaced a finished video")
	}
}

// The voice is longer than the estimate. What is missing is named in seconds, never looped.
func TestVoiceLongerThanFootage(t *testing.T) {
	ctx := context.Background()
	f := textFarm(t, newWriterMock())
	f.library(t, bridges(14)...)
	id := f.held(t)
	if err := f.approve(t, id); err != nil {
		t.Fatal(err)
	}
	v, sb := f.board(t, id)
	spans := make([]span, len(sb.Scenes))
	for i := range spans {
		spans[i] = span{int64(i) * 20000, int64(i+1) * 20000}
	}
	t.Setenv("PIPE_SCOUT_EMPTY", "1")
	before := len(f.searches(t))
	_, _, err := f.fitToVoice(ctx, v.Variant, &sb, spans, nil)
	if err == nil || !strings.Contains(err.Error(), "бракує матеріалу для сцен") || len(f.searches(t)) != before+1 {
		t.Fatal(err, len(f.searches(t))-before)
	}
	if p := sb.Scenes[0].Pick; p.State != sceneShort || p.Have >= 20 || len(sb.ShotIDs) != 0 {
		t.Fatalf("%+v", p)
	}
}

func TestPinnedShotIsCheckedToo(t *testing.T) {
	ctx := context.Background()
	f := textFarm(t, newWriterMock())
	ids := f.library(t, append(bridges(14), clip{name: "pin", ms: 5000, tags: []string{"sea"}, page: "https://youtu.be/pin"})...)
	if err := f.Store.PinTopicShot(ctx, ids["pin"], true); err != nil {
		t.Fatal(err)
	}
	open := func() scenePick {
		sb := topicStoryboard{TopicID: f.topic.ID, Genre: "facts", Scenes: []storyScene{{Visual: "city bridge", Sec: 3, Narration: "x"}}}
		c, err := newCasting(ctx, f.Engine, "", "brand_en", &sb)
		if err != nil {
			t.Fatal(err)
		}
		if err := c.run(ctx); err != nil {
			t.Fatal(err)
		}
		return *sb.Scenes[0].Pick
	}
	if p := open(); p.Shot == "" || p.Shot == ids["pin"] {
		t.Fatalf("%+v", p)
	}
	if err := f.Store.SetFootageGrant(ctx, ids["pin"], &rights.Grant{Kind: rights.Own}, regressNow); err != nil {
		t.Fatal(err)
	}
	if p := open(); p.Shot != ids["pin"] || p.By != byAuthor || p.State != sceneOK {
		t.Fatalf("%+v", p)
	}
}

// A defect is answered by a spare shot of the same scene, and the choice of a person is never replaced.
func TestRepairTakesTheSpareOfTheScene(t *testing.T) {
	sb := topicStoryboard{ShotIDs: []string{"a", "b"}, Scenes: []storyScene{
		{Pick: &scenePick{Shot: "a", By: byPicture, State: sceneOK, Spare: []string{"banned", "a2"}}}, {Pick: &scenePick{Shot: "b", By: byAuthor, State: sceneOK, Spare: []string{"b2"}}}}}
	cuts := []renderCut{{Shot: "a", Scene: 1, End: 1000}, {Shot: "b", Scene: 2, Start: 1000, End: 2000}, {Shot: "b2", Scene: 2, Start: 2000, End: 3000}}
	bad := replacePicked(&sb, cuts, []float64{.5, 1.5, 2.5}, map[string]bool{"banned": true})
	if !slices.Equal(bad, []string{"a", "b2"}) || !slices.Equal(sb.ShotIDs, []string{"a2", "b"}) || sb.Scenes[0].Pick.By != byRepair || len(sb.Scenes[1].Pick.Spare) != 0 {
		t.Fatalf("%v %v %+v", bad, sb.ShotIDs, sb.Scenes[0].Pick)
	}
}

// Vision answers about webcams, the crop and the subject separately. A webcam in the last frame is enough.
func TestVisionVerdict(t *testing.T) {
	yes, no := true, false
	for _, tc := range []struct {
		shot  visionShot
		clean bool
		found []string
	}{
		{visionShot{IsClean: &yes}, true, nil}, // an old answer without the new fields
		{visionShot{IsClean: &yes, Found: []string{"webcam", "webcam", "cat"}}, false, []string{"webcam"}},
		{visionShot{IsClean: &yes, Related: &no}, false, nil},
		{visionShot{IsClean: &yes, Related: &yes, CropOK: &no}, true, nil}, // only the montage of scenes needs the crop
	} {
		if v := tc.shot.verdict("x"); v.IsClean != tc.clean || !slices.Equal(v.Look.Found, tc.found) {
			t.Errorf("%+v: %+v", tc.shot, v)
		}
	}
	if wantedList(nil) != "none" || wantedList([]string{" a  b ", ""}) != `"a b"` {
		t.Fatal("wanted list")
	}
}
