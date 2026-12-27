package pipeline

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"farms/internal/config"
	"farms/internal/db"
	"farms/internal/direction"
	"farms/internal/rights"
	"farms/internal/staging"
)

// SceneChoice is one shot the author may put into a scene, with the reason for its place in the list.
type SceneChoice struct {
	ShotID string        `json:"shot_id"`
	State  string        `json:"state"` // ok | review | reject
	Reason string        `json:"reason"`
	Score  *float64      `json:"score,omitempty"`
	Sec    float64       `json:"sec"`
	Title  string        `json:"title"`
	Source string        `json:"source_url"`
	Rights rights.Permit `json:"rights"`
	Usable bool          `json:"usable"`          // may be picked by hand
	Scene  int           `json:"scene,omitempty"` // the scene that already shows it
}

// SceneView is everything the inspector of one scene shows.
type SceneView struct {
	Scene     int            `json:"scene"`
	Revision  string         `json:"revision"`
	Narration string         `json:"narration"`
	Visual    string         `json:"visual"`
	Need      direction.Need `json:"need"`
	Pick      *scenePick     `json:"pick"`
	Sec       float64        `json:"sec"`
	Want      float64        `json:"want_sec"` // with the reserve
	Choices   []SceneChoice  `json:"choices"`
}

const maxChoices = 12

func openCasting(ctx context.Context, s *db.Store, root, id string) (*casting, db.VariantView, error) {
	v, err := s.GetVariantView(ctx, id)
	if err != nil {
		return nil, v, err
	}
	var sb topicStoryboard
	if json.Unmarshal([]byte(v.ScriptJSON), &sb) != nil || sb.Genre == "" || len(sb.Scenes) == 0 {
		return nil, v, errors.New("добір за сценами доступний для сценаріїв із жанром")
	}
	cfg, _ := config.Load(filepath.Join(root, ".env")) // which engine speaks decides whether a dialogue is possible
	c, err := newCasting(ctx, &Engine{Root: root, Store: s, Config: cfg}, v.ID, v.BrandID, &sb)
	return c, v, err
}

// OpenScene compares the library with one scene. It reads the saved scores and starts nothing.
func OpenScene(ctx context.Context, s *db.Store, root, id string, scene int) (SceneView, error) {
	c, v, err := openCasting(ctx, s, root, id)
	if err != nil {
		return SceneView{}, err
	}
	if scene < 1 || scene > len(c.sb.Scenes) {
		return SceneView{}, errors.New("такої сцени немає")
	}
	i, sc := scene-1, c.sb.Scenes[scene-1]
	out := SceneView{Scene: scene, Revision: StoryRevision(v), Narration: sc.Narration, Visual: sc.Visual, Need: c.sb.needOf(i), Pick: sc.Pick,
		Sec: sc.Sec, Want: math.Round(sc.Sec*direction.Reserve*10) / 10, Choices: []SceneChoice{}}
	used := map[string]int{}
	for k, other := range c.sb.Scenes {
		if other.Pick != nil && other.Pick.Shot != "" {
			used[other.Pick.Shot] = k + 1
		}
	}
	rank := map[string]float64{}
	for j, sh := range c.pool {
		verdict := c.judge(i, j, false)
		choice := SceneChoice{ShotID: sh.ID, State: verdict.State, Reason: verdict.Reason, Sec: float64(sh.DurationMs) / 1000, Title: shotTitle(sh),
			Source: sh.SourceURL, Rights: sh.Permit(c.grants), Usable: c.judge(i, j, true).State == direction.Fits, Scene: used[sh.ID]}
		rank[sh.ID] = verdict.Rank
		if score := c.scores.of(strings.TrimSpace(sc.Visual), sh.ID); !math.IsNaN(score) {
			choice.Score = &score
			if verdict.State == direction.Reject {
				rank[sh.ID] = score - 1
			}
		} else if verdict.State == direction.Reject {
			rank[sh.ID] = -2
		}
		if at := choice.Scene; !choice.Usable || at > 0 && at != scene {
			rank[sh.ID] -= 4 // what cannot be taken goes below everything that can
		}
		out.Choices = append(out.Choices, choice)
	}
	slices.SortStableFunc(out.Choices, func(a, b SceneChoice) int { return cmp.Compare(rank[b.ShotID], rank[a.ShotID]) })
	out.Choices = out.Choices[:min(len(out.Choices), maxChoices)]
	return out, nil
}

func shotTitle(sh db.TopicShot) string {
	return cmp.Or(sh.SourceTitle, strings.Join(sh.VisualTags, ", "), sh.ID)
}

// choose puts a shot into a scene for its author. own is a record of the event itself, so it gets no label
// of an illustration. The age of the footage is told in any case.
func (c *casting) choose(i int, id string, own bool) error {
	j := c.index(id)
	if j < 0 {
		return errors.New("кадр недоступний для цього ролика")
	}
	if v := c.judge(i, j, true); v.State != direction.Fits {
		return errors.New("кадр не можна взяти: " + v.Reason)
	}
	var spare []string
	for k := range c.sb.Scenes {
		p := c.sb.Scenes[k].Pick
		if p == nil {
			continue
		}
		if k != i && p.Shot == id {
			return fmt.Errorf("цей кадр уже стоїть у сцені %d", k+1)
		}
		p.Spare = slices.DeleteFunc(slices.Clone(p.Spare), func(x string) bool { return x == id })
		if k == i {
			spare = p.Spare
		}
	}
	p := &scenePick{Shot: id, By: byAuthor, State: sceneOK, Reason: "обрано вручну", Spare: spare, Year: direction.Year(c.pool[j].TakenAt)}
	if p.Label = c.labelOf(i, c.pool[j], p.Year); own && c.pool[j].SourceURL != db.IllustrationSource && p.Label == direction.Illustration {
		p.Label = ""
	}
	for _, x := range append([]string{id}, spare...) {
		if k := c.index(x); k >= 0 {
			p.Have += float64(c.pool[k].DurationMs) / 1000
		}
	}
	p.Have = math.Round(p.Have*10) / 10
	if sc := &c.sb.Scenes[i]; !sc.Show.NeedsShot() {
		sc.Show = sc.Show.Footage(c.hosted && c.sb.Style != staging.Shots)
	}
	c.sb.Scenes[i].Pick = p
	return nil
}

// PickShot replaces the shot of one scene. The words, their approval and the voice stay as they were.
func PickShot(ctx context.Context, s *db.Store, root, id, revision string, scene int, shotID string, own bool, now time.Time) error {
	c, v, err := openCasting(ctx, s, root, id)
	if err != nil {
		return err
	}
	if r := StoryRevision(v); r == "" || r != revision {
		return ErrScriptChanged
	}
	if scene < 1 || scene > len(c.sb.Scenes) {
		return errors.New("такої сцени немає")
	}
	bare := !c.sb.directed()
	if err := c.choose(scene-1, shotID, own); err != nil {
		return err
	}
	if bare {
		// The choice of the author comes first, the library fills the other scenes around it. The search
		// waits for the approval.
		c.keep = func(p *scenePick) bool { return p.fixed() }
		c.assign()
	}
	return c.save(ctx, v, now)
}

func (c *casting) save(ctx context.Context, v db.VariantView, now time.Time) error {
	c.sb.takePicks()
	return c.store(ctx, v, now)
}

// FindShots makes one more search for a single scene. A scene without a shot takes the best answer, any
// other keeps its shot and only gets new alternatives.
func FindShots(ctx context.Context, o PassOptions, id, revision string, scene int) (found int, err error) {
	err = withLockedEngine(ctx, o, func(e *Engine, _ string) error {
		found, err = e.findShots(ctx, id, revision, scene)
		return err
	})
	return found, err
}

func (e *Engine) findShots(ctx context.Context, id, revision string, scene int) (int, error) {
	c, v, err := openCasting(ctx, e.Store, e.Root, id)
	if err != nil {
		return 0, err
	}
	if r := StoryRevision(v); r == "" || r != revision {
		return 0, ErrScriptChanged
	}
	if scene < 1 || scene > len(c.sb.Scenes) {
		return 0, errors.New("такої сцени немає")
	}
	before := map[string]bool{}
	for _, sh := range c.pool {
		before[sh.ID] = true
	}
	open := c.sb.Scenes[scene-1].Pick
	c.e, c.look, c.rounds = e, []int{scene - 1}, 1
	c.keep, c.only = func(p *scenePick) bool { return p.State != sceneMissing }, true
	if err := c.run(ctx); err != nil {
		return 0, err
	}
	found := 0
	for _, sh := range c.pool {
		if !before[sh.ID] {
			found++
		}
	}
	if open == nil || open.State != sceneMissing && open.State != sceneShort {
		return found, nil
	}
	return found, c.save(ctx, v, e.now())
}

// syncPicks keeps the choices of a directed video in line with a manual edit.
func (c *casting) syncPicks(before topicStoryboard) error {
	var changed []int
	for i := range c.sb.Scenes {
		sc, id := &c.sb.Scenes[i], c.sb.ShotIDs[i]
		if !sc.Show.NeedsShot() {
			if id == "" {
				continue
			}
			sc.Show = sc.Show.Footage(c.hosted && c.sb.Style != staging.Shots) // a shot was put into a drawn scene
		}
		p := *before.Scenes[i].Pick
		sc.Pick = &p
		switch {
		case p.Shot != id:
			p.Shot, changed = "", append(changed, i)
		case p.By != byAuthor && sc.Narration != before.Scenes[i].Narration:
			p.State, p.Confirmed, p.Reason = sceneReview, false, "текст сцени змінився, перевірте кадр"
		}
	}
	for _, i := range changed {
		if err := c.choose(i, c.sb.ShotIDs[i], false); err != nil {
			return fmt.Errorf("сцена %d: %w", i+1, err)
		}
	}
	return nil
}
