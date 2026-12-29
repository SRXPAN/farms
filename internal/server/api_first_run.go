package server

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"time"
	"unicode/utf8"

	"farms/internal/db"
	"farms/internal/editorial"
	"farms/internal/models"
	"farms/internal/monetize"
	"farms/internal/pipeline"
	"farms/internal/regions"
)

func (s *Server) firstRunRoutes() {
	s.mux.HandleFunc("GET /api/first-run", s.handleFirstRun)
	s.mux.HandleFunc("PUT /api/first-run", s.handleFirstRunNote)
	s.mux.HandleFunc("POST /api/first-run/brand", s.handleFirstRunBrand)
	s.mux.HandleFunc("POST /api/first-run/clips", s.handleFirstRunClip)
	s.mux.HandleFunc("POST /api/first-run/make", s.handleFirstRunMake)
	s.mux.HandleFunc("POST /api/first-run/save", s.handleFirstRunSave)
	s.mux.HandleFunc("POST /api/first-run/folder", s.handleFirstRunFolder)
	s.mux.HandleFunc("POST /api/first-run/show", s.handleFirstRunShow)
}

// firstRunMarkets are the languages the voices read word by word.
func firstRunMarkets() (out []regions.Region) {
	for _, r := range regions.All() {
		if r.LengthUnit == "words" {
			out = append(out, r)
		}
	}
	return out
}

func ownWords(language string) [2]int { return editorial.OwnWords(language, 0) }

func (s *Server) firstRunReply(w http.ResponseWriter, r *http.Request, status int) {
	v, err := s.firstRunSee(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, errors.New("не вдалося прочитати стан майстра"))
		return
	}
	writeJSON(w, status, v)
}

func (s *Server) handleFirstRun(w http.ResponseWriter, r *http.Request) {
	s.firstRunReply(w, r, http.StatusOK)
}

// handleFirstRunNote keeps what the person has typed or chosen. Only the given fields change.
func (s *Server) handleFirstRunNote(w http.ResponseWriter, r *http.Request) {
	var b struct {
		PCSeen *bool   `json:"pc_seen"`
		Hidden *bool   `json:"hidden"`
		Title  *string `json:"title"`
		Text   *string `json:"text"`
		// The words under the typed ones, as this window knows them. Another window may have written since.
		WasTitle *string   `json:"was_title"`
		WasText  *string   `json:"was_text"`
		Shots    *[]string `json:"shots"`
		Restart  bool      `json:"restart"` // another video: the brand and the folder stay
	}
	if decodeJSON(r, &b) != nil || b.Title != nil && utf8.RuneCountInString(*b.Title) > 300 || b.Text != nil && utf8.RuneCountInString(*b.Text) > 20000 {
		invalid(w)
		return
	}
	_, err := s.firstRunChange(r.Context(), func(d *firstRunDoc) error {
		if b.Restart {
			d.Title, d.Text, d.Shots, d.Variant, d.Problem, d.Saved, d.SavedOf, d.Hidden = "", "", []string{}, "", "", "", "", false
		}
		if b.PCSeen != nil {
			d.PCSeen = *b.PCSeen
		}
		if b.Hidden != nil {
			d.Hidden = *b.Hidden
		}
		if stale(b.Title, b.WasTitle, d.Title) || stale(b.Text, b.WasText, d.Text) {
			return errFirstRunTyped
		}
		if b.Title != nil {
			d.Title = *b.Title
		}
		if b.Text != nil {
			d.Text = *b.Text
		}
		if b.Shots != nil {
			for _, id := range *b.Shots {
				if !slices.Contains(d.Shots, id) {
					return errors.New("цього кліпу немає серед доданих")
				}
			}
			d.Shots = append([]string{}, *b.Shots...)
		}
		return nil
	})
	if errors.Is(err, errFirstRunTyped) {
		writeErr(w, http.StatusConflict, err)
		return
	}
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	s.firstRunReply(w, r, http.StatusOK)
}

var errFirstRunTyped = errors.New("текст уже змінили в іншому вікні")

// stale tells that the kept words are neither the ones the window started from nor the ones it brings.
func stale(next, was *string, kept string) bool {
	return next != nil && was != nil && kept != *was && kept != *next
}

func (s *Server) handleFirstRunBrand(w http.ResponseWriter, r *http.Request) {
	var b struct {
		ID       string `json:"brand_id"`
		Name     string `json:"name"`
		Language string `json:"language"`
	}
	if decodeJSON(r, &b) != nil || b.ID != "" && !models.IsValidSafeID(b.ID) {
		invalid(w)
		return
	}
	if err := db.CheckBrandName(b.Name); b.ID == "" && err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if _, err := s.firstRunBrand(r.Context(), b.ID, b.Name, b.Language); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	s.firstRunReply(w, r, http.StatusOK)
}

// newFirstBrand asks only for a name and a language. Everything else is the usual market of the language, and every
// video waits for a person.
func (s *Server) newFirstBrand(ctx context.Context, name, language string) (db.Brand, error) {
	i := slices.IndexFunc(firstRunMarkets(), func(m regions.Region) bool { return m.Locale == language })
	if i < 0 {
		return db.Brand{}, errors.New("виберіть мову озвучки")
	}
	m := firstRunMarkets()[i]
	b, err := s.opts.Store.CreateNamedBrand(ctx, db.Brand{Name: name, Niche: "Власні відео", Language: m.Locale, MarketCountry: m.Code,
		TargetTimezone: m.Timezone, TemplateID: "default"}, time.Now())
	if err != nil {
		return b, err
	}
	return b, s.opts.Store.SetBrandPolicy(ctx, b.ID, withDefaults(monetize.Policy{}, false), time.Now())
}

// handleFirstRunClip takes one MP4 the usual way and remembers it at once, so a closed window does not lose it.
func (s *Server) handleFirstRunClip(w http.ResponseWriter, r *http.Request) {
	d, err := s.firstRunChange(r.Context(), func(d *firstRunDoc) error { return s.firstRunTopicOf(r.Context(), d) })
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	r.SetPathValue("id", d.Topic)
	sh, ok := s.takeUpload(w, r)
	if !ok {
		return
	}
	if _, err := s.firstRunChange(r.Context(), func(d *firstRunDoc) error {
		if !slices.Contains(d.Shots, sh.ID) {
			d.Shots = append(d.Shots, sh.ID)
		}
		return nil
	}); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	s.firstRunReply(w, r, http.StatusCreated)
}

// handleFirstRunMake saves the order and starts the only part that takes time.
func (s *Server) handleFirstRunMake(w http.ResponseWriter, r *http.Request) {
	if s.run.isRunning() {
		writeErr(w, http.StatusConflict, errors.New("програма ще працює над попереднім завданням, зачекайте або зупиніть його"))
		return
	}
	if s.partsMissing(w, nil) {
		return
	}
	var opts pipeline.PassOptions
	d, err := s.firstRunChange(r.Context(), func(d *firstRunDoc) error {
		if err := s.firstRunTopicOf(r.Context(), d); err != nil {
			return err
		}
		t, err := s.opts.Store.GetTopic(r.Context(), d.Topic)
		if err != nil {
			return err
		}
		if opts, err = s.firstRunOptions(t.Language); err != nil {
			return err
		}
		id, err := pipeline.SaveOwn(r.Context(), opts, s.firstRunMaterial(*d))
		if err != nil {
			return err
		}
		d.Variant, d.Problem = id, ""
		return nil
	})
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if _, err = s.startOwn(d.Variant, opts); err != nil {
		writeErr(w, http.StatusConflict, err)
		return
	}
	s.firstRunReply(w, r, http.StatusAccepted)
}

// startOwn makes a saved text of an author from its last finished part. The wizard remembers why it has stopped.
func (s *Server) startOwn(id string, opts pipeline.PassOptions) (runSnapshot, error) {
	problem := func(ctx context.Context, text string) {
		_, _ = s.firstRunChange(context.WithoutCancel(ctx), func(now *firstRunDoc) error {
			if now.Variant == id {
				now.Problem = text
			}
			return nil
		})
	}
	return s.startJob("Кадрівка "+id, false, func(ctx context.Context) (*pipeline.RunSummary, string, error) {
		problem(ctx, "")
		err := pipeline.RenderOwn(ctx, opts, id)
		if err != nil && !s.run.isStopped() {
			problem(ctx, err.Error())
		}
		return nil, "Відео готове", err
	})
}
