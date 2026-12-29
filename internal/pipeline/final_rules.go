package pipeline

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"

	"farms/internal/audioassets"
	"farms/internal/db"
	"farms/internal/editorial"
	"farms/internal/outbox"
	"farms/internal/qc"
	"farms/internal/staging"
	"farms/internal/verdict"
)

func sortedKeys[T any](m map[int]T) []int { return slices.Sorted(maps.Keys(m)) }

// ruleCriteria says which part of the score a remark of the editor belongs to.
var ruleCriteria = map[string]string{
	"number": verdict.Facts, "no_fact": verdict.Facts, "cause": verdict.Facts, "fiction": verdict.Facts, "assumption": verdict.Facts, "unsupported": verdict.Facts,
	"structure": verdict.Logic, "weak_transition": verdict.Logic, "contradiction": verdict.Logic,
	"hook": verdict.Hook, "caption": verdict.Hook, "vague_hook": verdict.Hook, "false_title": verdict.Hook,
	"empty_scene": verdict.Lines, "filler": verdict.Lines, "repeat": verdict.Lines, "cta": verdict.Lines, "no_value": verdict.Lines, "unnatural": verdict.Lines,
	"no_answer": verdict.Answer,
}

// finalInput is everything the check of one finished video reads.
type finalInput struct {
	v      db.Variant
	sb     topicStoryboard
	m      renderManifest
	rules  editorial.Rules
	stale  error // why the evidence could not be confirmed again
	shots  []db.FootageState
	host   error  // why the drawn character may not be published any more
	words  string // what the viewer reads
	starts map[int]int64
	ends   map[int]int64
}

func (in *finalInput) sceneOf(id string) (int, int64) {
	i := slices.IndexFunc(in.sb.Scenes, func(sc storyScene) bool { return sc.ID == id })
	return i + 1, in.starts[i+1]
}

func finding(level, criterion, code string, scene int, at int64, why, fix string) verdict.Finding {
	return verdict.Finding{Code: code, Criterion: criterion, Level: level, Scene: scene, At: at, Why: why, Fix: fix, By: "rules"}
}

// textFindings repeats the free rules on the text that was really used.
func (in *finalInput) textFindings() (out []verdict.Finding) {
	if strings.TrimSpace(in.sb.HookText) == "" {
		out = append(out, finding(verdict.Block, verdict.Hook, "empty_hook", 1, 0, "На початку немає напису з обіцянкою", "Напиши хук: 5–9 слів про предмет історії"))
	}
	unproven := false
	for _, p := range editorial.Check(in.sb.script(), in.rules) {
		if p.Code == "number" && in.rules.Report == nil {
			unproven = true // said once below, as an unknown
			continue
		}
		scene, at := in.sceneOf(p.Scene)
		level := verdict.Must
		if p.Level == editorial.Block {
			level = verdict.Block
		} else if p.Level == editorial.Remark {
			level = verdict.Note
		}
		f := finding(level, ruleCriteria[p.Code], p.Code, scene, at, p.Why, p.Fix)
		if f.Criterion == verdict.Facts {
			f.Action = verdict.Recheck
		}
		out = append(out, f)
	}
	says := slices.ContainsFunc(in.sb.Scenes, func(sc storyScene) bool { return sc.Stance == editorial.Fact })
	if in.rules.Report == nil && (says || unproven) {
		out = append(out, finding(verdict.Unknown, verdict.Facts, "no_research", 0, 0, "Твердження ролика не звірено з джерелами", "Увімкни дослідження теми або перевір факти самостійно"))
	}
	switch {
	case in.stale == nil:
	case errors.Is(in.stale, errNewFacts):
		out = append(out, finding(verdict.Block, verdict.Facts, "facts_changed", 0, 0, "Джерела більше не підтверджують текст ролика", "Напиши новий сценарій за оновленим дослідженням"))
	case errors.Is(in.stale, errNoMark):
		out = append(out, finding(verdict.Block, verdict.Facts, "fiction_mark", 1, 0, "Вигадану історію не названо вигаданою", "Додай позначку в першу сцену та в підпис"))
	default:
		f := finding(verdict.Unknown, verdict.Facts, "evidence_old", 0, 0, "Джерела застаріли, і їх не вдалося перевірити ще раз", "Повтори перевірку, коли джерела відповідатимуть")
		f.Action = verdict.Recheck
		out = append(out, f)
	}
	return out
}

// graphicFindings proves every card again. The proven cards are what the picture is compared with.
func (in *finalInput) graphicFindings() (map[int]*staging.Graphic, []verdict.Finding) {
	cards, ev := map[int]*staging.Graphic{}, proofsOf(in.rules.Report, in.rules.Given)
	var out []verdict.Finding
	for i, sc := range in.sb.Scenes {
		if sc.Show == nil || sc.Show.Type != staging.Scheme || sc.Show.Graphic == nil {
			continue
		}
		g, err := sc.Show.Graphic.Prove(sc.Narration, in.sb.needOf(i).Kind, ev)
		if err != nil {
			f := finding(verdict.Block, verdict.Facts, "graphic_facts", i+1, in.starts[i+1], "Графіку не підтверджено: "+err.Error(), "Виправ дані графіки або додай джерело")
			f.Action = verdict.Recheck
			out, g = append(out, f), sc.Show.Graphic
		}
		cards[i+1] = g
	}
	return cards, out
}

// shotFindings looks at the rights and at what Vision has said about every shot.
func (in *finalInput) shotFindings() (out []verdict.Finding) {
	byID := map[string]db.FootageState{}
	for _, sh := range in.shots {
		byID[sh.ID] = sh
	}
	used, asked := map[string]int{}, map[string]bool{}
	for _, c := range in.m.Cuts {
		if c.Shot == "" {
			continue
		}
		scene := max(1, c.Scene)
		if first, again := used[c.Shot]; again && first != scene {
			out = append(out, finding(verdict.Note, verdict.Shots, "same_shot", scene, c.Start, fmt.Sprintf("Той самий кадр уже був у сцені %d", first), "Вибери інший кадр"))
		}
		if used[c.Shot] = scene; asked[c.Shot] {
			continue
		}
		asked[c.Shot] = true
		var pick *scenePick
		if scene <= len(in.sb.Scenes) {
			pick = in.sb.Scenes[scene-1].Pick
		}
		own := pick.fixed() && pick.Shot == c.Shot
		say := func(level, code, why, fix string) {
			f := finding(level, verdict.Shots, code, scene, c.Start, why, fix)
			if !own && level != verdict.Unknown {
				f.Action = verdict.Reshoot
			}
			out = append(out, f)
		}
		sh, known := byID[c.Shot]
		look := sh.Look
		switch {
		case !known:
			say(verdict.Block, "no_shot", "Кадру вже немає в бібліотеці, його права невідомі", "Вибери інший кадр")
			continue
		case sh.Refused != "":
			say(verdict.Block, "rights", fmt.Sprintf("Кадр «%s» не можна публікувати: %s", sh.Name, sh.Refused), "Підтверди права або заміни кадр")
			continue
		}
		if own {
			continue // a person has looked at it
		}
		switch {
		case len(look.Found) > 0:
			say(verdict.Block, "foreign_shot", "У кадрі є чуже: "+strings.Join(look.Found, ", "), "Заміни кадр")
		case look.Related != nil && !*look.Related:
			say(verdict.Must, "unrelated", "Кадр не стосується теми", "Заміни кадр")
		case look.Related == nil: // a frame that fits the screen may still show something else
			say(verdict.Unknown, "unlooked", "Зміст кадру ніхто не переглядав", "Переглянь сцену або повтори аналіз кадрів")
		case pick != nil && pick.Shot == c.Shot && pick.By == byTags:
			say(verdict.Unknown, "only_tags", "Кадр підібрано лише за тегами, зображення не порівнювали", "Переглянь сцену або повтори підбір")
		}
	}
	return out
}

// readingFindings compares what the viewer reads with what the voice says, and names the measured faults.
func (in *finalInput) readingFindings() (out []verdict.Finding) {
	if in.words == "" {
		out = append(out, finding(verdict.Unknown, verdict.Captions, "no_captions", 0, 0, "Субтитрів не знайдено", "Змонтуй ролик ще раз"))
	} else if scene, ok := in.sb.readsAs(in.words); !ok {
		f := finding(verdict.Block, verdict.Captions, "other_words", scene, in.starts[scene], "Субтитри не збігаються зі словами диктора", "Склади субтитри цієї сцени ще раз")
		f.Action = verdict.Recompose
		out = append(out, f)
	}
	r := in.m.Captions
	if r == nil {
		return append(out, finding(verdict.Unknown, verdict.Captions, "captions_unmeasured", 0, 0, "Субтитри не виміряно", "Змонтуй ролик ще раз"))
	}
	say := func(level, criterion, code string, notes []captionNote, why, fix, action string) {
		if len(notes) == 0 {
			return
		}
		at := notes[0].At
		f := finding(level, criterion, code, in.at(at), at, fmt.Sprintf("%s: %d, перший «%s»", why, len(notes), notes[0].Text), fix)
		f.Action = action
		out = append(out, f)
	}
	say(verdict.Must, verdict.Layout, "caption_covers", r.Covers, "Субтитри закривають важливе", "Зменш субтитри або змінь їх висоту", verdict.Relayout)
	say(verdict.Note, verdict.Captions, "caption_flash", r.Flashes, "Субтитри коротші за пів секунди", "Склади слова в довшу групу", "")
	say(verdict.Note, verdict.Captions, "caption_fast", r.Fast, "Субтитри зашвидкі для читання", "Скороти репліку або сповільни голос", "")
	say(verdict.Note, verdict.Captions, "caption_split", r.Splits, "Розірвані словосполучення", "Збільш групу слів", "")
	if r.Overlaps+r.Late > 0 || r.Widest > r.Room {
		f := finding(verdict.Must, verdict.Captions, "caption_size", 0, 0, "Субтитри накладаються або виходять за межі", "Зменш розмір субтитрів")
		f.Action = verdict.Relayout
		out = append(out, f)
	}
	return out
}

// voiceFindings repeats what was measured while the narration was made.
func (in *finalInput) voiceFindings(root string, platforms []string) (out []verdict.Finding) {
	r := in.m.Speech
	if r == nil {
		out = append(out, finding(verdict.Unknown, verdict.Voice, "voice_unmeasured", 0, 0, "Озвучку не виміряно", "Прослухай ролик"))
	} else {
		if len(r.Problems) > 0 {
			out = append(out, finding(verdict.Must, verdict.Voice, "voice_text", 0, 0, strings.Join(r.Problems, "; "), "Прослухай і переозвуч ці репліки"))
		}
		if r.Control != nil && len(r.Control.Doubts) > 0 {
			d := r.Control.Doubts[0]
			out = append(out, finding(verdict.Must, verdict.Voice, "voice_doubt", in.at(d.At), d.At,
				fmt.Sprintf("У тексті «%s», почуто «%s». Таких місць: %d", d.Want, d.Heard, len(r.Control.Doubts)), "Прослухай це місце"))
		}
		if r.Skipped != "" {
			out = append(out, finding(verdict.Unknown, verdict.Voice, "voice_control", 0, 0, "Контрольне розпізнавання озвучки не виконано", "Прослухай ролик"))
		}
	}
	if in.m.Drift > maxDriftMs {
		out = append(out, finding(verdict.Must, verdict.Voice, "drift", 0, 0, fmt.Sprintf("Кадри розходяться з голосом на %d мс", in.m.Drift), "Змонтуй ролик ще раз"))
	}
	for _, platform := range platforms {
		if err := audioassets.Check(root, in.v.RenderManifest, platform); err != nil {
			f := finding(verdict.Block, verdict.Voice, "audio_rights", 0, 0, "Музику або звук не можна використати: "+err.Error(), "Змонтуй ролик з іншим звуком")
			f.Action = verdict.Recompose
			return append(out, f)
		}
	}
	return out
}

// stageFindings names the characters that are not where the plan wanted them.
func (in *finalInput) stageFindings() (out []verdict.Finding) {
	for _, s := range in.m.Stage {
		if s.Problem == "" {
			continue
		}
		level := verdict.Note
		if s.Must {
			level = verdict.Block
		}
		out = append(out, finding(level, verdict.Layout, "host", s.Scene, s.Start, "Ведучий: "+s.Problem, "Перевір образ ведучого або зміни показ сцени"))
	}
	return out
}

// technical turns a failed file into reasons with the same shape as every other one.
func technical(rep qc.Report) (out []verdict.Finding) {
	for _, c := range rep.Checks {
		if c.OK {
			continue
		}
		criterion := verdict.Layout
		switch c.Name {
		case "audio":
			criterion = verdict.Voice
		case "opening", "freeze", "picture":
			criterion = verdict.Shots
		case "sync":
			criterion = verdict.Captions
		}
		out = append(out, finding(verdict.Block, criterion, "qc_"+c.Name, 0, 0, "Технічна перевірка: "+c.Detail, "Змонтуй ролик ще раз"))
	}
	return out
}

func (in *finalInput) at(ms int64) int {
	for _, n := range sortedKeys(in.starts) {
		if ms >= in.starts[n] && ms < in.ends[n] {
			return n
		}
	}
	return 0
}

// readsAs compares the letters and digits alone: a caption may split a long word or change its case. It returns the
// first scene that is read differently from its text.
func (s topicStoryboard) readsAs(words string) (int, bool) {
	got := []rune(letters(words))
	for i, sc := range s.Scenes {
		want := []rune(letters(sc.said()))
		if len(got) < len(want) || string(got[:len(want)]) != string(want) {
			return i + 1, false
		}
		got = got[len(want):]
	}
	return len(s.Scenes), len(got) == 0
}

// said is what is really spoken in a scene: a dialogue has its own words.
func (sc storyScene) said() string {
	if sc.Show == nil || sc.Show.Type != staging.Dialogue || len(sc.Show.Turns) == 0 {
		return sc.Narration
	}
	var out []string
	for _, t := range sc.Show.Turns {
		out = append(out, t.Text)
	}
	return strings.Join(out, " ")
}

func letters(text string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return unicode.ToLower(r)
		}
		return -1
	}, text)
}

// readInput gathers everything the free rules need.
func (e *Engine) readInput(ctx context.Context, v db.Variant, sb topicStoryboard, m renderManifest) (*finalInput, error) {
	in := &finalInput{v: v, sb: sb, m: m, starts: map[int]int64{}, ends: map[int]int64{}}
	for _, c := range m.Cuts {
		n := max(1, c.Scene)
		if _, known := in.starts[n]; !known {
			in.starts[n] = c.Start
		}
		in.ends[n] = c.End
	}
	if in.stale = e.checkEvidence(ctx, v.ID, sb); ctx.Err() != nil {
		return nil, ctx.Err()
	}
	report, _, err := videoEvidence(ctx, e.Store, v.ID)
	if err != nil {
		in.stale = err
	}
	topic, err := e.Store.GetTopic(ctx, sb.TopicID)
	if err != nil {
		return nil, err
	}
	text, err := e.Store.ScriptText(ctx, v.ID)
	if err != nil {
		return nil, err
	}
	view, err := e.Store.GetVariantView(ctx, v.ID)
	if err != nil {
		return nil, err
	}
	genre, _ := editorial.Find(sb.Genre)
	in.rules = textRules(e.Root, v.Language, genre, report, []string{topic.Query, topic.AngleBrief, ReadReview(text).Brief}, view.CTAApplied)
	if in.shots, err = e.Store.FootageStates(ctx, v.ID); err != nil {
		return nil, err
	}
	if in.host, err = e.wornRefusal(ctx, v); err != nil {
		return nil, err
	}
	if raw, err := os.ReadFile(filepath.Join(filepath.Dir(*v.VideoPath), "subs.ass")); err == nil {
		in.words = outbox.Spoken(string(raw))
	}
	return in, nil
}
