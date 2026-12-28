package server

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"farms/internal/components"
	"farms/internal/pipeline"
)

// The first-run wizard keeps one small document: what the person has already done. Every step reads the farm itself
// again, so closing the window at any moment loses nothing and never makes a second brand or video.

const firstRunKey = "first_run"

// firstRunTopic holds the texts of an author. The autopilot never takes it: a new topic is off by default.
const firstRunTopic = "Мої тексти"

type firstRunSavedFile struct {
	Ext    string `json:"ext"` // ".mp4", ".srt", ".jpg", ".txt"
	Name   string `json:"name"`
	Path   string `json:"path"`
	Status string `json:"status"` // "written", "existing", "preserved_user_file", "missing_source", "failed"
	SHA256 string `json:"sha256,omitempty"`
	Bytes  int64  `json:"bytes,omitempty"`
	Detail string `json:"detail,omitempty"`
}

type firstRunDoc struct {
	PCSeen     bool                `json:"pc_seen"`
	Hidden     bool                `json:"hidden"` // «Пропустити»
	Brand      string              `json:"brand"`
	Topic      string              `json:"topic"`
	Variant    string              `json:"variant"`
	Title      string              `json:"title"`
	Text       string              `json:"text"`
	Shots      []string            `json:"shots"`
	Problem    string              `json:"problem"` // why the last attempt stopped
	Folder     string              `json:"folder"`  // chosen by the person
	Saved      string              `json:"saved"`   // the MP4 outside the farm
	SavedOf    string              `json:"saved_of"`
	SavedFiles []firstRunSavedFile `json:"saved_files"`
	Done       bool                `json:"done"` // a video has been saved at least once
}

func (s *Server) firstRunDoc(ctx context.Context) (firstRunDoc, error) {
	d := firstRunDoc{Shots: []string{}, SavedFiles: []firstRunSavedFile{}}
	raw, ok, err := s.opts.Store.GetRuntimeState(ctx, firstRunKey)
	if err != nil || !ok {
		return d, err
	}
	if json.Unmarshal([]byte(raw), &d) != nil {
		return firstRunDoc{Shots: []string{}, SavedFiles: []firstRunSavedFile{}}, nil // an unreadable note is not a reason to lock a person out
	}
	if d.Shots == nil {
		d.Shots = []string{}
	}
	if d.SavedFiles == nil {
		d.SavedFiles = []firstRunSavedFile{}
	}
	return d, nil
}

// firstRunChange reads, changes and keeps the document as one step.
func (s *Server) firstRunChange(ctx context.Context, change func(*firstRunDoc) error) (firstRunDoc, error) {
	s.first.Lock()
	defer s.first.Unlock()
	d, err := s.firstRunDoc(ctx)
	if err != nil {
		return d, err
	}
	if err := change(&d); err != nil {
		return d, err
	}
	raw, err := json.Marshal(d)
	if err != nil {
		return d, err
	}
	return d, s.opts.Store.SetRuntimeState(ctx, firstRunKey, string(raw), time.Now())
}

type firstRunVoice struct {
	Language string `json:"language"`
	Voice    string `json:"voice"` // local, online or empty
	Words    [2]int `json:"words"`
	Title    string `json:"sample_title"`
	Text     string `json:"sample_text"`
}

type firstRunClip struct {
	ID    string  `json:"id"`
	Title string  `json:"title"`
	Sec   float64 `json:"sec"`
	Lost  bool    `json:"lost"`
}

type firstRunVideo struct {
	State  string  `json:"state"` // working, stopped, failed or ready
	Reason string  `json:"reason,omitempty"`
	Sec    float64 `json:"sec,omitempty"`
	Bytes  int64   `json:"bytes,omitempty"`
	At     string  `json:"at,omitempty"`
}

type firstRunView struct {
	firstRunDoc
	Step      string          `json:"step"` // the first step that is not finished
	Started   bool            `json:"started"`
	Voices    []firstRunVoice `json:"voices"`
	BrandName string          `json:"brand_name"`
	Language  string          `json:"language"`
	Clips     []firstRunClip  `json:"clips"`
	Video     *firstRunVideo  `json:"video,omitempty"`
	Target    string          `json:"target"` // where the next file goes
	Online    []string        `json:"online"` // brands whose owner has chosen the online voice
}

func (s *Server) firstRunSee(ctx context.Context) (firstRunView, error) {
	d, err := s.firstRunDoc(ctx)
	if err != nil {
		return firstRunView{}, err
	}
	v := firstRunView{firstRunDoc: d, Voices: s.firstRunVoices(), Clips: []firstRunClip{}, Started: d.PCSeen || d.Brand != "" || d.Text != ""}
	if v.Target = d.Folder; v.Target == "" {
		v.Target = videosFolder()
	}
	v.Online = []string{}
	brands, err := s.opts.Store.ListBrands(ctx)
	if err != nil {
		return v, err
	}
	for _, b := range brands {
		if st, err := s.opts.Store.GetStudioBrand(ctx, b.ID); err == nil && st.TTSEngine == "edge" {
			v.Online = append(v.Online, b.ID)
		}
	}
	brand, err := s.opts.Store.GetBrandByID(ctx, d.Brand)
	if err != nil {
		v.Brand, v.Topic, v.Variant, v.Shots = "", "", "", []string{}
	} else {
		v.BrandName, v.Language = brand.Name, brand.Language
	}
	for _, id := range v.Shots {
		c := firstRunClip{ID: id}
		if sh, err := s.opts.Store.GetTopicShot(ctx, id); err != nil || !s.available(sh.FilePath) {
			c.Lost = true
		} else {
			c.Title, c.Sec = sh.SourceTitle, float64(sh.DurationMs)/1000
		}
		v.Clips = append(v.Clips, c)
	}
	if v.Variant != "" {
		if v.Video = s.firstRunVideo(ctx, d); v.Video == nil {
			v.Variant = "" // the person has deleted it
		}
	}
	v.Step = s.firstRunStep(v)
	return v, nil
}

func (s *Server) firstRunStep(v firstRunView) string {
	switch {
	case !v.PCSeen:
		return "pc"
	case components.MissingBase(s.opts.Root) != nil || !slices.ContainsFunc(v.Voices, func(l firstRunVoice) bool { return l.Voice != "" }):
		return "parts"
	case v.Brand == "":
		return "brand"
	case v.Video == nil:
		return "material"
	case v.Video.State != "ready":
		return "result"
	case v.Saved == "" || v.SavedOf != v.Variant:
		return "result"
	}
	return "save"
}

// firstRunVideo tells the state of the video in one word and, when it has stopped, why.
func (s *Server) firstRunVideo(ctx context.Context, d firstRunDoc) *firstRunVideo {
	v, err := s.opts.Store.GetVariantView(ctx, d.Variant)
	if err != nil {
		return nil
	}
	out := &firstRunVideo{At: v.UpdatedAt}
	run := s.run.snapshot()
	switch {
	case run.Running && run.Kind == "Кадрівка "+v.ID:
		out.State = "working"
	case v.Status == "REVIEW_BUFFER" || v.Status == "READY":
		out.State = "ready"
		if v.DurationSec != nil {
			out.Sec = *v.DurationSec
		}
		if out.Bytes = s.fileSize(s.mediaPath(ctx, v, deref(v.VideoPath), "video.mp4")); out.Bytes == 0 {
			out.State, out.Reason = "failed", "файл відео зник із диска"
		}
	case d.Problem != "":
		out.State, out.Reason = "failed", d.Problem
	case v.ErrorReason != "":
		out.State, out.Reason = "failed", v.ErrorReason
	default: // also a text that was stopped before its voice: only «Створити» makes a video here
		out.State = "stopped"
	}
	return out
}

func (s *Server) firstRunVoices() []firstRunVoice {
	out := []firstRunVoice{}
	cfg, err := s.loadConfig()
	if err != nil {
		return out
	}
	for _, r := range firstRunMarkets() {
		sample := firstRunSample(r.Locale)
		out = append(out, firstRunVoice{Language: r.Locale, Voice: pipeline.OwnVoice(s.opts.Root, cfg, r.Locale), Words: ownWords(r.Locale), Title: sample[0], Text: sample[1]})
	}
	return out
}

// firstRunOptions refuses a language nobody can read. Which voice reads the text is decided by the pipeline.
func (s *Server) firstRunOptions(language string) (pipeline.PassOptions, error) {
	opts, err := s.optionsFor(ownScript)
	if err != nil {
		return opts, err
	}
	if pipeline.OwnVoice(s.opts.Root, opts.Config, language) == "" {
		return opts, components.MissingVoice(language)
	}
	return opts, nil
}

const ownScript = `{"genre":"own"}`

// firstRunBrand takes an existing brand or makes one. A second press finds the first brand.
func (s *Server) firstRunBrand(ctx context.Context, id, name, language string) (firstRunDoc, error) {
	return s.firstRunChange(ctx, func(d *firstRunDoc) error {
		name = strings.Join(strings.Fields(name), " ")
		if id == "" {
			brands, err := s.opts.Store.ListBrands(ctx)
			if err != nil {
				return err
			}
			for _, b := range brands {
				if strings.EqualFold(b.Name, name) && b.Language == language {
					id = b.ID
				}
			}
		}
		if id != "" {
			if _, err := s.opts.Store.GetBrandByID(ctx, id); err != nil {
				return errors.New("цей бренд уже видалено, виберіть інший")
			}
		} else {
			b, err := s.newFirstBrand(ctx, name, language)
			if err != nil {
				return err
			}
			id = b.ID
			s.feed.add("info", "Створено бренд "+b.ID+" ("+b.Language+")")
		}
		if d.Brand != id { // clips and videos belong to their brand
			d.Brand, d.Topic, d.Variant, d.Shots, d.Problem = id, "", "", []string{}, ""
		}
		return nil
	})
}

func (s *Server) firstRunTopicOf(ctx context.Context, d *firstRunDoc) error {
	if d.Brand == "" {
		return errors.New("спершу виберіть бренд")
	}
	t, _, err := s.opts.Store.EnsureTopic(ctx, d.Brand, firstRunTopic, nil, time.Now())
	d.Topic = t.ID
	return err
}

func (s *Server) firstRunMaterial(d firstRunDoc) pipeline.OwnText {
	return pipeline.OwnText{TopicID: d.Topic, VariantID: d.Variant, Title: d.Title, Text: d.Text, Shots: d.Shots}
}
