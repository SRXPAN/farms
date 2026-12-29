package pipeline

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"

	"farms/internal/db"
	"farms/internal/editorial"
	"farms/internal/mascots"
	"farms/internal/research"
	"farms/internal/staging"
)

// The plan of the show: which scenes are footage, which are told by the host or drawn from checked data.

// byStage marks a scene that is drawn, so it has no shot and never waits for one.
const byStage = "stage"

// stageSet is everything the plan of one video depends on.
type stageSet struct {
	order  staging.Order
	proofs staging.Evidence
}

func (e *Engine) stageFor(ctx context.Context, brandID, style, genre string, report *research.Report, given []string, text string) stageSet {
	host, who, hosted := e.hostOf(ctx, brandID)
	return stageSet{
		order: staging.Order{Style: staging.Style(style, host.ShowStyle, genre), Host: hosted && drawable(who),
			Talk: hosted && e.canTalk(ctx, brandID), Sober: staging.Sober(genre, text)},
		proofs: proofsOf(report, given),
	}
}

// drawable reports a character whose files are still in place.
func drawable(who mascots.Choice) bool {
	_, err := os.Stat(who.Path)
	return err == nil
}

// proofsOf lists what the graphics may show. Without research only the author's own words are left.
func proofsOf(report *research.Report, given []string) staging.Evidence {
	out := staging.Evidence{Known: editorial.Rules{Report: report, Given: given}.Known(), Facts: map[string]string{}}
	if report == nil {
		return out
	}
	out.Fiction = report.Kind == "fiction"
	for _, f := range report.Usable() {
		out.Facts[f.ID] = f.Text
		for _, p := range f.Proofs {
			out.Quotes = append(out.Quotes, p.Quote)
		}
	}
	return out
}

func (s topicStoryboard) line(i int) staging.Line {
	sc := s.Scenes[i]
	return staging.Line{Text: sc.Narration, Mood: sc.Mood, Need: s.needOf(i), Offer: sc.Show}
}

// plan gives every scene its show and forgets the shots of the scenes that are drawn now.
func (s *topicStoryboard) plan(set stageSet) {
	lines := make([]staging.Line, len(s.Scenes))
	for i := range s.Scenes {
		lines[i] = s.line(i)
	}
	s.Style = set.order.Style
	for i, show := range staging.Plan(lines, set.order, set.proofs) {
		s.Scenes[i].Show = show
	}
}

func (s topicStoryboard) planned() bool { return len(s.Scenes) > 0 && s.Scenes[0].Show != nil }

// drawn is the pick of a scene without footage: it is ready as soon as it is planned.
func (sc *storyScene) drawn() *scenePick {
	p := &scenePick{State: sceneOK, By: byStage, Reason: "пояснює ведучий", Have: sc.Sec}
	switch sc.Show.Type {
	case staging.Scheme:
		p.Reason, p.Label = "схема за перевіреними даними", sc.Show.Graphic.Label
	case staging.Dialogue:
		p.Reason = "розмова двох персонажів"
	}
	return p
}

// cover tells a scene without a fitting shot in another honest way. The choice of a person is not replaced.
func (s *topicStoryboard) cover(set stageSet) {
	for i := range s.Scenes {
		sc := &s.Scenes[i]
		if sc.Pick == nil || sc.Pick.State != sceneMissing && sc.Pick.State != sceneShort || sc.Pick.Lost {
			continue
		}
		if show, ok := staging.Cover(sc.Show, s.line(i), set.order, set.proofs); ok {
			why := sc.Pick.Reason
			sc.Show = show
			sc.Pick = sc.drawn()
			sc.Pick.Reason = "замість кадру " + sc.Pick.Reason
			if why != "" {
				sc.Pick.Reason += ": " + why
			}
		}
	}
	// Scenes without footage may now stand in a row.
	shows, lines := make([]*staging.Show, len(s.Scenes)), make([]staging.Line, len(s.Scenes))
	for i := range s.Scenes {
		shows[i], lines[i] = s.Scenes[i].Show, s.line(i)
	}
	staging.Vary(shows, lines, set.order, set.proofs)
	for i := range s.Scenes {
		if sc := &s.Scenes[i]; shows[i] != sc.Show {
			why := ""
			if sc.Pick != nil {
				_, why, _ = strings.Cut(sc.Pick.Reason, ": ")
			}
			sc.Show = shows[i]
			sc.Pick = sc.drawn()
			if why != "" {
				sc.Pick.Reason = "замість кадру " + sc.Pick.Reason + ": " + why
			}
		}
	}
}

// stageGap explains why the drawn scenes cannot be made. An empty answer means they can.
func (e *Engine) stageGap(ctx context.Context, brandID string, sb topicStoryboard) string {
	_, who, hosted := e.hostOf(ctx, brandID)
	return sb.stageGap(hosted && drawable(who), func() bool { return e.canTalk(ctx, brandID) })
}

func (s topicStoryboard) stageGap(host bool, talks func() bool) string {
	var out []string
	for _, k := range []struct {
		open func(*staging.Show) bool
		text string
	}{
		{func(s *staging.Show) bool { return s.NeedsHost() && !host },
			"сцени %s потребують ведучого, а його вимкнено або файл зник: увімкніть маскота в студії «Монтаж» чи змініть вигляд сцени"},
		{func(s *staging.Show) bool { return s != nil && s.Type == staging.Dialogue && !talks() },
			"діалог у сценах %s потребує другого голосу, а для мови бренду його немає: змініть рушій у студії «Голос» або зробіть монолог у студії «Монтаж»"},
	} {
		var list []string
		for i, sc := range s.Scenes {
			if k.open(sc.Show) {
				list = append(list, fmt.Sprint(i+1))
			}
		}
		if len(list) > 0 {
			out = append(out, fmt.Sprintf(k.text, strings.Join(list, ", ")))
		}
	}
	return strings.Join(out, "; ")
}

// CheckStyle refuses an impossible show before a topic is added or a model is called.
func CheckStyle(ctx context.Context, s *db.Store, root, brandID string, o StoryOrder) error {
	if o.Style == "" {
		return nil
	}
	if !slices.Contains(staging.Styles, o.Style) {
		return errors.New("невідомий стиль показу")
	}
	if o.Style != staging.Hosted {
		return nil
	}
	if o.Genre == "" {
		return errors.New("стиль «Ведучий» потребує жанру: спершу пишеться текст")
	}
	if _, who, ok := (&Engine{Root: root, Store: s}).hostOf(ctx, brandID); !ok || !drawable(who) {
		return errors.New("стиль «Ведучий» неможливий: персонажа вимкнено в студії «Монтаж»")
	}
	return nil
}

// restage repeats the checks after the words of a scene have changed. A choice of the author stays if it is
// still true, otherwise the author hears why.
func (s *topicStoryboard) restage(before topicStoryboard, set stageSet) error {
	if !s.planned() {
		return nil
	}
	for i := range s.Scenes {
		sc := &s.Scenes[i]
		if sc.Show == nil || sc.Show.NeedsShot() || sc.Narration == before.Scenes[i].Narration {
			continue
		}
		show := *sc.Show
		var err error
		if show.Graphic != nil {
			show.Graphic, err = show.Graphic.Prove(sc.Narration, s.needOf(i).Kind, set.proofs)
		}
		if show.Type == staging.Dialogue && !staging.Speaks(show.Turns, sc.Narration) {
			err = errors.New("репліки діалогу не збігаються з новим текстом")
		}
		if err != nil && show.By == staging.ByAuthor {
			return fmt.Errorf("сцена %d: %w. Змініть вигляд сцени в студії «Монтаж»", i+1, err)
		}
		if err != nil || show.Type == staging.Scheme && show.Graphic.Kind == staging.Number {
			show.Graphic = nil // the number of the old words does not belong to the new ones
			var ok bool
			line := s.line(i)
			line.Offer = &show
			var next *staging.Show
			if next, ok = staging.Cover(&show, line, set.order, set.proofs); !ok {
				return fmt.Errorf("сцена %d більше не має схеми: оберіть кадр або ведучого в студії «Монтаж»", i+1)
			}
			show = *next
		}
		sc.Show = &show
		sc.Pick = sc.drawn()
	}
	return nil
}

// stageSet of an editor uses the evidence the author sees.
func (e StoryEditor) stageSet(root string) stageSet {
	return (&Engine{Root: root, Store: e.store}).stageFor(context.Background(), e.before.BrandID, e.story.Style, e.story.Genre, e.facts, e.given,
		strings.Join(e.story.narration(), " "))
}

// written is the answer of the writer. Its offers for the show are optional, so one that is malformed is
// dropped and the text stays.
type written struct{ topicStoryboard }

func (w *written) UnmarshalJSON(raw []byte) error {
	if json.Unmarshal(raw, &w.topicStoryboard) == nil {
		return nil
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		return err
	}
	scenes, _ := doc["scenes"].([]any)
	for _, sc := range scenes {
		if m, ok := sc.(map[string]any); ok {
			delete(m, "show")
		}
	}
	clean, err := json.Marshal(doc)
	if err != nil {
		return err
	}
	w.topicStoryboard = topicStoryboard{}
	return json.Unmarshal(clean, &w.topicStoryboard)
}
