package pipeline

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"strings"
	"time"

	"farms/internal/artpack"
	"farms/internal/db"
	"farms/internal/direction"
	"farms/internal/staging"
)

// StageScene is how one scene is shown, for the montage studio.
type StageScene struct {
	Scene  int               `json:"scene"`
	Text   string            `json:"text"`
	Sec    float64           `json:"sec"`
	Show   *staging.Show     `json:"show"`
	Pose   string            `json:"pose"` // the gesture the rules give when the author sets none
	Shot   string            `json:"shot_id,omitempty"`
	State  string            `json:"state,omitempty"`
	Reason string            `json:"reason,omitempty"`
	Offer  *staging.Graphic  `json:"offer,omitempty"` // a scheme that needs no more data than the words of the scene
	Turns  []staging.Turn    `json:"turns,omitempty"` // a start for a dialogue: the sentences by turns
	Facts  map[string]string `json:"facts,omitempty"`
}

// StageView is everything the editor of the show needs.
type StageView struct {
	Revision string         `json:"revision"`
	Style    string         `json:"style"`
	Host     string         `json:"host"` // the name of the character, empty when it is off
	Motion   string         `json:"motion"`
	Side     string         `json:"side"`
	Size     int            `json:"size_pct"`
	Talks    bool           `json:"talks"`            // there is a voice for a second character
	Layers   []artpack.File `json:"layers,omitempty"` // drawings of the library the author may pick
	Scenes   []StageScene   `json:"scenes"`
}

func (c *casting) stage(ctx context.Context) (stageSet, error) {
	report, _, err := videoEvidence(ctx, c.e.Store, c.variant)
	if err != nil {
		return stageSet{}, err
	}
	t, err := c.e.Store.GetTopic(ctx, c.sb.TopicID)
	if err != nil {
		return stageSet{}, err
	}
	text, err := c.e.Store.ScriptText(ctx, c.variant)
	if err != nil {
		return stageSet{}, err
	}
	return c.e.stageFor(ctx, c.brand, c.sb.Style, c.sb.Genre, report, []string{t.Query, t.AngleBrief, ReadReview(text).Brief}, strings.Join(c.sb.narration(), " ")), nil
}

// settle gives a plan to a text from before the show: the same footage with the same host in the corner.
func (s *topicStoryboard) settle(host bool) {
	if s.planned() {
		return
	}
	for i := range s.Scenes {
		s.Scenes[i].Show = (&staging.Show{Emotion: staging.Feel("", s.Scenes[i].Mood, true)}).Footage(host)
		s.Scenes[i].Show.By = ""
	}
}

// OpenStage reads the plan of one video and starts nothing.
func OpenStage(ctx context.Context, s *db.Store, root, id string) (StageView, error) {
	c, v, err := openCasting(ctx, s, root, id)
	if err != nil {
		return StageView{}, err
	}
	set, err := c.stage(ctx)
	if err != nil {
		return StageView{}, err
	}
	c.sb.settle(set.order.Host)
	style, who, _, err := c.host(ctx, v.ID)
	if err != nil {
		return StageView{}, err
	}
	out := StageView{Revision: StoryRevision(v), Style: set.order.Style, Side: style.Side, Size: style.SizePct, Talks: set.order.Talk}
	if set.order.Host {
		out.Host, out.Motion = who.Name, who.Motion
		if out.Host == "" {
			out.Host = "Власний персонаж"
		}
		if who.Edition != nil {
			out.Layers = who.Edition.Pack.Extra()
		}
	}
	shows, sec := c.sb.shows()
	moves := staging.Moves(shows, sec)
	for i, sc := range c.sb.Scenes {
		row := StageScene{Scene: i + 1, Text: sc.Narration, Sec: math.Round(sc.Sec*10) / 10, Show: sc.Show, Pose: moves[i].Pose, Turns: turnsOf(sc.Narration),
			Offer: staging.Derive(sc.Narration, c.sb.needOf(i).Kind, set.proofs), Facts: map[string]string{}}
		if sc.Pick != nil {
			row.Shot, row.State, row.Reason = sc.Pick.Shot, sc.Pick.State, sc.Pick.Reason
		}
		for _, f := range sc.Facts {
			if text := set.proofs.Facts[f]; text != "" {
				row.Facts[f] = text
			}
		}
		out.Scenes = append(out.Scenes, row)
	}
	return out, nil
}

// turnsOf offers the sentences of a scene to two speakers in turn. The author decides, the words do not change.
func turnsOf(text string) []staging.Turn {
	var out []staging.Turn
	var line []string
	for _, w := range strings.Fields(text) {
		if line = append(line, w); strings.ContainsAny(w[len(w)-1:], ".!?") && len(out) < staging.MaxTurns-1 {
			out = append(out, staging.Turn{Who: []string{"a", "b"}[len(out)%2], Text: strings.Join(line, " ")})
			line = nil
		}
	}
	if len(line) > 0 {
		out = append(out, staging.Turn{Who: []string{"a", "b"}[len(out)%2], Text: strings.Join(line, " ")})
	}
	if len(out) < 2 {
		return nil
	}
	return out
}

// draft checks what an author has set for one scene. Data without a proof is refused with a reason.
func (c *casting) draft(i int, show staging.Show, set stageSet) (*staging.Show, error) {
	sc := c.sb.Scenes[i]
	show.By = staging.ByAuthor
	if show.Emotion == "" {
		show.Emotion = staging.Neutral
	}
	if show.Type != staging.Dialogue {
		show.Turns, show.Guest = nil, ""
	}
	if show.Type == staging.Scheme && show.Graphic == nil {
		show.Graphic = staging.Derive(sc.Narration, c.sb.needOf(i).Kind, set.proofs)
	}
	if err := show.Check(); err != nil {
		return nil, err
	}
	if show.Graphic != nil {
		g, err := show.Graphic.Prove(sc.Narration, c.sb.needOf(i).Kind, set.proofs)
		if err != nil && show.Type == staging.Scheme {
			return nil, err
		}
		show.Graphic = g // a kept scheme that lost its proof is forgotten
	}
	if show.Type == staging.Dialogue && !staging.Speaks(show.Turns, sc.Narration) {
		return nil, errors.New("репліки мають разом складати текст сцени")
	}
	if show.NeedsHost() && !set.order.Host {
		return nil, errors.New("маскота вимкнено: увімкніть його в розділі «Маскот» або зніміть вимогу ведучого")
	}
	return &show, nil
}

// SetShow changes how one scene is shown. The words, their approval and the voice stay as they were, so the
// next render repeats only the pictures, the montage and the check.
func SetShow(ctx context.Context, s *db.Store, root, id, revision string, scene int, show staging.Show, now time.Time) error {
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
	set, err := c.stage(ctx)
	if err != nil {
		return err
	}
	c.sb.settle(set.order.Host)
	next, err := c.draft(scene-1, show, set)
	if err != nil {
		return err
	}
	sc := &c.sb.Scenes[scene-1]
	drawn := !sc.Show.NeedsShot()
	sc.Show = next
	switch {
	case !c.sb.directed(): // the shots are looked for after the approval of the text
		return c.store(ctx, v, now)
	case !next.NeedsShot():
		sc.Pick = sc.drawn()
	case drawn:
		sc.Pick = nil
		c.keep = func(p *scenePick) bool { return p != nil }
		c.assign()
	}
	return c.save(ctx, v, now)
}

// StageFrame is the request for one real frame of a scene, with a draft that is not saved yet.
func StageFrame(ctx context.Context, s *db.Store, root, id string, scene int, show staging.Show) (map[string]any, error) {
	c, v, err := openCasting(ctx, s, root, id)
	if err != nil {
		return nil, err
	}
	if scene < 1 || scene > len(c.sb.Scenes) {
		return nil, errors.New("такої сцени немає")
	}
	set, err := c.stage(ctx)
	if err != nil {
		return nil, err
	}
	c.sb.settle(set.order.Host)
	i := scene - 1
	next, err := c.draft(i, show, set)
	if err != nil {
		return nil, err
	}
	sc := &c.sb.Scenes[i]
	sc.Show = next
	seg := segment{Scene: 1, Show: next, DurationMs: int64(max(1.6, sc.Sec) * 1000)}
	if !next.NeedsShot() {
		seg.Label = sc.drawn().Label
	} else {
		if sc.Pick == nil || c.index(sc.Pick.Shot) < 0 {
			return nil, errors.New("кадр цієї сцени ще не обрано: його знайде пошук після схвалення тексту")
		}
		sh := c.pool[c.index(sc.Pick.Shot)]
		seg.ShotID, seg.ShotPath, seg.SourceMs, seg.Label, seg.Year = sh.ID, sh.FilePath, sh.DurationMs, sc.Pick.Label, sc.Pick.Year
	}
	_, scenes := montage([]segment{seg}, storyVoice{}, "", v.Language)
	out := montageExtras(c.e.montageOf(ctx, c.brand))
	style, who, hosted, err := c.host(ctx, v.ID)
	if err != nil {
		return nil, err
	}
	one := topicStoryboard{Scenes: []storyScene{*sc}, Genre: c.sb.Genre}
	hostExtras(out, style, who, hosted && set.order.Host, one, []span{{EndMs: seg.DurationMs}})
	c.e.stageExtras(out, who, hosted && set.order.Host, one)
	c.e.wear(out, style, who, *c.sb, i)
	out["mode"], out["scene"], out["text"], out["project_root"] = "scene_frame", scenes[0], sc.Narration, root
	if i == 0 {
		out["hook_text"] = c.sb.HookText
	}
	return out, nil
}

// labelOf is what the viewer is told about a shot. A picture of the owner is never shown as a record.
func (c *casting) labelOf(i int, sh db.TopicShot, year string) string {
	if sh.SourceURL == db.IllustrationSource {
		return direction.Illustration
	}
	return direction.Label(c.sb.needOf(i), c.sb.Genre, year)
}

func (c *casting) store(ctx context.Context, v db.VariantView, now time.Time) error {
	text, err := c.e.Store.ScriptText(ctx, v.ID)
	if err != nil {
		return err
	}
	raw, err := json.Marshal(c.sb)
	if err != nil {
		return err
	}
	if err := c.e.Store.SaveStoryboard(ctx, v.Variant, c.sb.TopicID, c.sb.ShotIDs, string(raw), c.sb.HookSummary, true, text, now); err != nil {
		return ErrScriptChanged
	}
	why := c.sb.waits()
	if gap := c.e.stageGap(ctx, c.brand, *c.sb); gap != "" {
		why = strings.TrimPrefix(why+"; "+gap, "; ")
	}
	if why != "" {
		return c.e.Store.NoteScript(ctx, v.ID, why)
	}
	return nil
}
