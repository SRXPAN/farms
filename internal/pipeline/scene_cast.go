package pipeline

import (
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"

	"farms/internal/db"
	"farms/internal/direction"
	"farms/internal/rights"
)

// Who chose the shot of a scene.
const (
	byPicture = "picture" // the picture model
	byTags    = "tags"    // only the tags: the model was not there
	byAuthor  = "author"
	byRepair  = "repair" // the quality check asked for another one
)

// States of a scene. Only scenes with material that lasts can be rendered.
const (
	sceneOK      = "ok"
	sceneReview  = "review"  // a person has to look
	sceneShort   = "short"   // the shot fits, the seconds do not last
	sceneMissing = "missing" // nothing fits: a picture has to be made or chosen
)

// scenePick is the shot of one scene and the reason for it.
type scenePick struct {
	Shot      string   `json:"shot,omitempty"`
	By        string   `json:"by,omitempty"`
	State     string   `json:"state"`
	Score     *float64 `json:"score,omitempty"`
	Reason    string   `json:"reason,omitempty"`
	Label     string   `json:"label,omitempty"` // what the viewer is told about the picture
	Year      string   `json:"year,omitempty"`
	Spare     []string `json:"spare,omitempty"` // continuations and replacements, checked by the same rules
	Have      float64  `json:"have_sec"`
	Confirmed bool     `json:"confirmed,omitempty"` // a person looked at it
	Lost      bool     `json:"lost,omitempty"`      // the author's own shot is gone: only the author decides what comes next
}

func (p *scenePick) fixed() bool {
	return p != nil && p.Shot != "" && (p.By == byAuthor || p.Confirmed)
}

// directed is a video whose scenes were matched one by one.
func (s topicStoryboard) directed() bool { return len(s.Scenes) > 0 && s.Scenes[0].Pick != nil }

func (s topicStoryboard) needOf(i int) direction.Need {
	sc := s.Scenes[i]
	return direction.Complete(sc.Need, direction.Line{Role: sc.Role, Stance: sc.Stance, Visual: sc.Visual, Facts: len(sc.Facts)}, s.Genre)
}

// casting finds the shots for the scenes of one text.
type casting struct {
	e         *Engine
	sb        *topicStoryboard
	variant   string
	brand     string
	platforms []string
	grants    map[string]rights.Grant
	pictures  map[string]db.Picture
	pins      map[string]bool
	wishes    []string // tags of the client
	banned    map[string]bool
	keep      func(p *scenePick) bool // which choices stay
	rounds    int                     // how many searches are allowed
	look      []int                   // scenes that get another search even with a good shot
	only      bool                    // no other scene is searched for
	note      string                  // why a search did not help
	hosted    bool                    // the brand has a character for the corner
	pool      []db.TopicShot
	scores    *scoreBook
}

// errScoutDown is a search that never got an answer. Nothing is decided then: the same text tries again.
var errScoutDown = errors.New("пошук кадрів не вдався")

// maxCastPool bounds the comparison of pictures, least used shots first.
const maxCastPool = 400

func newCasting(ctx context.Context, e *Engine, variant, brand string, sb *topicStoryboard) (*casting, error) {
	c := &casting{e: e, sb: sb, variant: variant, brand: brand, keep: (*scenePick).fixed, rounds: makeScoutRounds}
	return c, c.load(ctx)
}

// load reads everything the rules depend on, without any adapter.
func (c *casting) load(ctx context.Context) (err error) {
	s := c.e.Store
	if c.platforms, err = s.BrandPlatforms(ctx, c.brand); err != nil {
		return err
	}
	if c.grants, err = s.FootageGrants(ctx, c.brand); err != nil {
		return err
	}
	if c.pictures, err = s.Pictures(ctx, c.brand, c.sb.TopicID); err != nil {
		return err
	}
	if c.pins, err = s.ShotPinMap(ctx, c.sb.TopicID); err != nil {
		return err
	}
	if c.variant != "" {
		tags, err := s.ClientShotTags(ctx, c.variant)
		if err != nil {
			return err
		}
		c.wishes = parseShotTagTokens(tags)
	}
	_, _, c.hosted = c.e.hostOf(ctx, c.brand)
	c.scores = openScores(c.e.Root, c.sb.TopicID)
	return c.reload(ctx)
}

// reload takes the clean shots of the topic, every file once.
func (c *casting) reload(ctx context.Context) error {
	all, err := c.e.Store.EditorialShots(ctx, c.sb.TopicID, c.variant)
	if err != nil {
		return err
	}
	c.pool = c.pool[:0:0]
	seen := map[string]bool{}
	for _, sh := range all {
		if c.banned[sh.ID] || seen[sh.FilePath] || sh.SHA256 != "" && seen[sh.SHA256] {
			continue
		}
		seen[sh.FilePath], seen[sh.SHA256] = true, sh.SHA256 != ""
		c.pool = append(c.pool, sh)
	}
	return nil
}

func (c *casting) facts(sh db.TopicShot) direction.Shot {
	out := direction.Shot{ID: sh.ID, Title: sh.SourceTitle, Tags: sh.VisualTags, Ms: sh.DurationMs, Found: sh.Look.Found, Crop: sh.Look.Crop,
		Rights: sh.Permit(c.grants).Covers(c.platforms...)}
	if sh.TextHint != nil {
		out.Text = sh.TextHint.Label
	}
	return out
}

func (c *casting) index(id string) int {
	return slices.IndexFunc(c.pool, func(sh db.TopicShot) bool { return sh.ID == id })
}

// measure compares the pictures of the usable shots with the scenes that are still open.
func (c *casting) measure(ctx context.Context) {
	var texts []string
	for _, sc := range c.sb.Scenes {
		if !sc.Show.NeedsShot() {
			continue
		}
		texts = append(texts, strings.TrimSpace(sc.Visual))
	}
	var usable []db.TopicShot
	for _, sh := range c.pool {
		if direction.Unsafe(c.facts(sh)) == "" && len(usable) < maxCastPool {
			usable = append(usable, sh)
		}
	}
	if err := c.scores.measure(ctx, c.e, c.brand, texts, usable); err != nil && c.e.Logger != nil && ctx.Err() == nil {
		c.e.Logger.Info("добір кадрів за зображенням пропущено", "reason", err)
	}
}

func (c *casting) judge(i, j int, chosen bool) direction.Verdict {
	sh, sc := c.pool[j], c.sb.Scenes[i]
	if p, ok := c.pictures[sh.ID]; ok && (p.Key == "" || len(p.Scenes) > 0 && !slices.Contains(p.Scenes, i+1)) {
		return direction.Verdict{State: direction.Reject, Reason: "ілюстрацію не дозволено для цієї сцени"}
	}
	v := direction.Judge(c.sb.needOf(i), sc.Visual, c.facts(sh), c.scores.of(strings.TrimSpace(sc.Visual), sh.ID), chosen)
	if v.State == direction.Fits && len(c.wishes) > 0 && shotMatchesTags(sh, c.wishes) {
		v.Rank += direction.Gain // what the client asked for goes first among equals
	}
	return v
}

// assign gives every scene its shots by the rules of the direction package.
func (c *casting) assign() {
	slots := make([]direction.Slot, len(c.sb.Scenes))
	ms := make([]int64, len(c.pool))
	for j, sh := range c.pool {
		ms[j] = sh.DurationMs
	}
	taken := map[int]bool{}
	lost := map[int]string{}
	for i, sc := range c.sb.Scenes {
		slots[i] = direction.Slot{Sec: sc.Sec, Fixed: -1}
		if !sc.Show.NeedsShot() || sc.Pick == nil || sc.Pick.Shot == "" || !c.keep(sc.Pick) {
			continue
		}
		if j := c.index(sc.Pick.Shot); j < 0 {
			lost[i] = "обраний кадр більше недоступний"
		} else if v := c.judge(i, j, true); v.State != direction.Fits {
			lost[i] = "обраний кадр не можна використати: " + v.Reason
		} else if !taken[j] {
			slots[i].Fixed, taken[j] = j, true
		}
	}
	pinned := false
	if first := c.sb.Scenes[0].Pick; c.sb.Scenes[0].Show.NeedsShot() && slots[0].Fixed < 0 && (first == nil || first.By != byAuthor) {
		for j, sh := range c.pool { // a pinned shot opens the video, but only a permitted and a clean one
			if c.pins[sh.ID] && !taken[j] && c.judge(0, j, true).State == direction.Fits {
				slots[0].Fixed, taken[j], pinned = j, true, true
				break
			}
		}
	}
	for i := range slots {
		for j := range c.pool {
			if !c.sb.Scenes[i].Show.NeedsShot() {
				slots[i].Row = append(slots[i].Row, direction.Verdict{State: direction.Reject})
				continue
			}
			slots[i].Row = append(slots[i].Row, c.judge(i, j, false))
		}
	}
	for i, part := range direction.Cast(slots, ms) {
		sc := &c.sb.Scenes[i]
		if !sc.Show.NeedsShot() {
			sc.Pick = sc.drawn()
			continue
		}
		old := sc.Pick
		if why, gone := lost[i]; gone && old.By == byAuthor {
			// Nobody replaces the choice of a person in silence.
			sc.Pick = &scenePick{State: sceneMissing, Reason: why, Lost: true}
			continue
		}
		p := &scenePick{State: sceneMissing, Have: math.Round(part.Have*10) / 10}
		sc.Pick = p
		if part.Main < 0 {
			p.Reason = c.closest(i, slots[i].Row)
			continue
		}
		sh := c.pool[part.Main]
		p.Shot, p.State = sh.ID, sceneOK
		v := slots[i].Row[part.Main]
		switch score := c.scores.of(strings.TrimSpace(sc.Visual), sh.ID); {
		case slots[i].Fixed == part.Main && pinned && i == 0:
			p.By, p.Reason = byAuthor, "закріплений кадр"
		case slots[i].Fixed == part.Main:
			p.By, p.Reason, p.Confirmed, p.Score, p.Label = old.By, old.Reason, old.Confirmed, old.Score, old.Label
			if old.State == sceneReview && !old.Confirmed {
				p.State = sceneReview
			}
		case math.IsNaN(score):
			p.By, p.Reason = byTags, v.Reason
		default:
			p.By, p.Reason, p.Score = byPicture, v.Reason, &score
		}
		if slots[i].Fixed != part.Main && v.State == direction.Doubt {
			p.State = sceneReview
		}
		if p.Year = direction.Year(sh.TakenAt); slots[i].Fixed != part.Main || pinned && i == 0 {
			p.Label = c.labelOf(i, sh, p.Year)
		}
		for _, j := range part.Spare {
			p.Spare = append(p.Spare, c.pool[j].ID)
		}
		if p.State == sceneOK && part.Have*1000+minSegmentMs < sc.Sec*1000 {
			p.State = sceneShort
		}
	}
}

// closest explains an empty scene by the shot that came nearest.
func (c *casting) closest(i int, row []direction.Verdict) string {
	if len(row) == 0 {
		return "кадрів теми ще немає"
	}
	best, why := -1.0, row[0].Reason
	for j, v := range row {
		if v.State != direction.Reject {
			return "придатні кадри зайняли інші сцени"
		}
		if score := c.scores.of(strings.TrimSpace(c.sb.Scenes[i].Visual), c.pool[j].ID); score > best && direction.Unsafe(c.facts(c.pool[j])) == "" {
			best, why = score, v.Reason
		}
	}
	return why
}

// lack lists the scenes a search may help, the empty ones first.
func (c *casting) lack() (scenes []int) {
	for _, state := range []string{sceneMissing, sceneShort} {
		for i, sc := range c.sb.Scenes {
			if sc.Pick.State == state {
				scenes = append(scenes, i)
			}
		}
	}
	return scenes
}

// run matches the library first and searches only for the pictures it does not have. A search that finds
// nothing is an answer too: the scene stays open and says what it needs.
func (c *casting) run(ctx context.Context) error {
	look := c.look
	for round := 0; ; {
		c.measure(ctx)
		if err := ctx.Err(); err != nil {
			return err
		}
		c.assign()
		lack := c.lack()
		if c.only {
			lack = nil
		}
		for _, i := range look {
			if !slices.Contains(lack, i) {
				lack = append(lack, i)
			}
		}
		look = nil
		found := false
		for ; !found && len(lack) > 0 && round < c.rounds; round++ {
			res, err := c.e.scoutScenes(ctx, c.sb, lack, round)
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if err != nil {
				return fmt.Errorf("%w: %w", errScoutDown, err)
			}
			if found = res.Clean > 0; !found && len(res.Warnings) > 0 {
				c.note = res.Warnings[0]
			}
		}
		if !found {
			return nil
		}
		c.note = ""
		if err := c.reload(ctx); err != nil {
			return err
		}
	}
}
