package pipeline

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"farms/internal/config"
	"farms/internal/db"
	"farms/internal/feeds"
	"farms/internal/models"
	"farms/internal/research"
)

func researchService(cfg config.Config, store *db.Store, extract feeds.ExtractFunc) research.Service {
	hosts := func(key string) []string {
		raw, _ := cfg.LookupSecret("RESEARCH_" + key)
		list, _ := research.ParseHosts(raw)
		return list
	}
	contact, _ := cfg.LookupSecret("RESEARCH_CONTACT")
	return research.Service{Store: store, Extract: extract, Domains: hosts("DOMAINS"), News: hosts("NEWS"), Primary: hosts("PRIMARY"), Gate: researchGate,
		Agent: research.SearchAgent(contact)}
}

// ResearchTopic is shared by operator previews and the locked production engine.
func ResearchTopic(ctx context.Context, svc research.Service, t db.Topic, angle string, settings *research.Settings, revision int64, refresh bool) (research.Report, *db.ResearchSnapshot, error) {
	state, err := svc.Store.ResearchState(ctx, t.ID)
	if err != nil {
		return research.Report{}, nil, err
	}
	if state.Revision == 0 && settings == nil {
		return research.Report{}, nil, nil
	}
	var options research.Settings
	if settings != nil {
		if revision != state.Revision {
			return research.Report{}, nil, db.ErrResearchChanged
		}
		options = *settings
		raw, err := json.Marshal(options)
		if err != nil {
			return research.Report{}, nil, err
		}
		state.Settings = string(raw)
	} else if json.Unmarshal([]byte(state.Settings), &options) != nil {
		return research.Report{}, nil, errors.New("не вдалося прочитати параметри дослідження")
	}
	brand, err := svc.Store.GetBrandByID(ctx, t.BrandID)
	if err != nil {
		return research.Report{}, nil, err
	}
	req := research.Request{Settings: options, Topic: t.ID, Brand: t.BrandID, Query: t.Query, Angle: strings.TrimSpace(angle + " " + t.AngleBrief), Language: t.Language, Country: brand.MarketCountry, Zone: brand.TargetTimezone}
	report, snap, err := svc.Run(ctx, req, state, refresh)
	if err != nil {
		return report, nil, err
	}
	return report, &snap, nil
}

func PreviewResearch(ctx context.Context, o PassOptions, t db.Topic, angle string, settings research.Settings, revision int64, refresh bool) (research.Report, *db.ResearchSnapshot, error) {
	svc := researchService(o.Config, o.Store, ArticleExtractor(o.Root, o.Config, o.Store, o.Logger))
	return ResearchTopic(ctx, svc, t, angle, &settings, revision, refresh)
}

// researchGate is one for the process: the search API wants serial calls and silence after a refusal.
var researchGate = research.NewGate()

func (e *Engine) research(ctx context.Context, t db.Topic, angle string) (research.Report, *db.ResearchSnapshot, error) {
	svc := researchService(e.Config, e.Store, e.pages())
	svc.Now = e.now
	report, snap, err := ResearchTopic(ctx, svc, t, angle, nil, 0, false)
	if err == nil && snap != nil && !report.Ready {
		return report, nil, errNoEvidence
	}
	return report, snap, err
}

var (
	errNoEvidence = errors.New("бракує підтверджених фактів. Перевірте джерела у студії «Сценарій»")
	errNewFacts   = db.ErrFactsChanged
	errNoMark     = errors.New("вигадану історію треба назвати вигаданою в першій сцені та підписі")
)

// grounds is what the writer of one order may rely on. Without research the topic keeps its old route.
type grounds struct {
	report   research.Report
	snapshot *db.ResearchSnapshot
}

func (e *Engine) evidence(ctx context.Context, t db.Topic, angle string) (grounds, error) {
	report, snap, err := e.research(ctx, t, angle)
	return grounds{report, snap}, err
}

// vars fills the context of the storyboard prompt. Titles of footage are no facts, so they are left out.
func (g grounds) vars(footage string) map[string]string {
	if g.snapshot == nil {
		return map[string]string{"fresh_context": footage, "fact_source": "the fresh context or common knowledge",
			"context_note": "titles of the newest footage found for this topic; use as hints, do not invent facts beyond common knowledge"}
	}
	source := "the evidence JSON above, nothing else"
	if g.fiction() {
		source = "the invented world of this story, never presented as real"
	}
	return map[string]string{"fresh_context": g.report.Prompt(), "fact_source": source, "context_note": "the checked evidence for this topic"}
}

func (g grounds) fiction() bool { return g.snapshot != nil && g.report.Kind == "fiction" }

// mark makes the core, not the model, responsible for the label of an invented story.
func (g grounds) mark(s *topicStoryboard, language string) error {
	if !g.fiction() {
		return nil
	}
	if !research.SaysFiction(s.CaptionText) {
		s.CaptionText = strings.TrimSpace(research.FictionMark(language) + " " + s.CaptionText)
	}
	return marked(*s)
}

func marked(s topicStoryboard) error {
	if len(s.Scenes) == 0 || !research.SaysFiction(s.Scenes[0].Narration) || !research.SaysFiction(s.CaptionText) {
		return errNoMark
	}
	return nil
}

// videoEvidence reads what a finished script was written from, nil for the old route.
func videoEvidence(ctx context.Context, s *db.Store, id string) (*research.Report, json.RawMessage, error) {
	raw, err := s.VideoResearch(ctx, id)
	if err != nil || len(raw) == 0 {
		return nil, nil, err
	}
	var r research.Report
	if json.Unmarshal(raw, &r) != nil || !r.Valid() || !r.Ready {
		return nil, nil, errors.New("пошкоджені докази, повторіть дослідження")
	}
	return &r, raw, nil
}

// checkEvidence runs before the voice is paid for. Outdated evidence is checked again: when every fact
// still stands, the script continues with the new version, otherwise it needs a new text.
func (e *Engine) checkEvidence(ctx context.Context, id string, sb topicStoryboard) error {
	r, raw, err := videoEvidence(ctx, e.Store, id)
	if err != nil || r == nil {
		return err
	}
	if r.Kind == "fiction" {
		return marked(sb)
	}
	if end, err := time.Parse(time.RFC3339, r.Until); err == nil && e.now().Before(end) {
		return nil
	}
	t, err := e.Store.GetTopic(ctx, sb.TopicID)
	if err != nil {
		return err
	}
	angle := ""
	if r.Kind == "news" {
		angle = "news" // the stricter policy of the script stays
	}
	now, snap, err := e.research(ctx, t, angle)
	if err != nil {
		return err
	}
	if snap == nil { // the research of this topic was switched off, so nobody can confirm the facts
		return errNoEvidence
	}
	if now.Kind == "fiction" || !now.Confirms(*r) {
		return errNewFacts
	}
	return e.Store.RebindResearch(ctx, t.ID, id, raw, snap)
}

// refreshEvidence renews the evidence of a finished video right before it goes out.
func (e *Engine) refreshEvidence(ctx context.Context, id string) error {
	v, err := e.Store.GetVariantView(ctx, id)
	if err != nil {
		return err
	}
	var sb topicStoryboard
	if err := json.Unmarshal([]byte(v.ScriptJSON), &sb); err != nil {
		return errors.New("пошкоджений сценарій ролика")
	}
	return e.checkEvidence(ctx, id, sb)
}

// EvidenceRefresh is the same check for the routes that deliver without a pipeline pass.
func EvidenceRefresh(o PassOptions) db.Refresh {
	return (&Engine{Root: o.Root, Config: o.Config, Store: o.Store, Logger: o.Logger}).refreshEvidence
}

// pages reads article pages with the runner of this engine, or with one built when a page really comes.
func (e *Engine) pages() feeds.ExtractFunc {
	if e.Runner != nil {
		return e.extractArticle
	}
	return ArticleExtractor(e.Root, e.Config, e.Store, e.Logger)
}

// evidenceFailure tells a script that needs its author from a source that may answer later.
func evidenceFailure(err error) models.CoreErrorCode {
	if errors.Is(err, errNewFacts) || errors.Is(err, errNoMark) {
		return models.CoreErrContentRejected
	}
	return models.CoreErrTransient
}
