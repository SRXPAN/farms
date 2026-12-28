package server

import (
	"errors"
	"net/http"
	"slices"
	"time"

	"farms/internal/components"
	"farms/internal/update"
)

const (
	updateFile  = 512 << 20 // the largest update file a person may choose
	kindTooFull = http.StatusInsufficientStorage
)

func (s *Server) updateRoutes() {
	s.mux.HandleFunc("GET /api/updates", s.handleUpdates)
	s.mux.HandleFunc("POST /api/updates/check", s.updateStep(func(*http.Request) error { return s.updates.Check() }))
	s.mux.HandleFunc("POST /api/updates/file", s.handleUpdateFile)
	s.mux.HandleFunc("POST /api/updates/prepare", s.updateStep(func(r *http.Request) error {
		var body struct {
			Version string `json:"version"`
		}
		if err := decodeJSON(r, &body); err != nil {
			return err
		}
		return s.updates.Prepare(body.Version)
	}))
	s.mux.HandleFunc("POST /api/updates/back", s.updateStep(func(*http.Request) error { return s.updates.Back() }))
	s.mux.HandleFunc("POST /api/updates/cancel", s.updateStep(func(*http.Request) error { s.updates.Cancel(); return nil }))
	s.mux.HandleFunc("POST /api/updates/drop", s.updateStep(func(*http.Request) error {
		s.unpause()
		s.updates.Drop()
		return nil
	}))
	s.mux.HandleFunc("POST /api/updates/pause", s.updateStep(func(*http.Request) error {
		if _, ok := s.updates.Prepared(); !ok {
			return errors.New("оновлення ще не підготовлено")
		}
		return s.pause()
	}))
	s.mux.HandleFunc("POST /api/updates/resume", s.updateStep(func(*http.Request) error { s.unpause(); return nil }))
}

// updateStep answers with the whole state after the step, so the window never guesses.
func (s *Server) updateStep(do func(*http.Request) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := do(r); err != nil {
			writeUpdateErr(w, err)
			return
		}
		s.handleUpdates(w, r)
	}
}

func writeUpdateErr(w http.ResponseWriter, err error) {
	code := http.StatusConflict
	if errors.Is(err, components.ErrNoSpace) {
		code = kindTooFull
	} else if errors.Is(err, update.ErrUntrusted) || errors.Is(err, update.ErrDamaged) {
		code = http.StatusUnprocessableEntity
	}
	writeErr(w, code, err)
}

type offerView struct {
	Version  string      `json:"version"`
	Released string      `json:"released"`
	Changes  []string    `json:"changes"`
	Cost     update.Cost `json:"cost"`
}

type preparedView struct {
	Kind    string   `json:"kind"`
	Version string   `json:"version"`
	Changes []string `json:"changes"`
	Parts   int      `json:"parts"`
}

type lastView struct {
	Kind     string       `json:"kind"`
	From     string       `json:"from"`
	To       string       `json:"to"`
	Phase    update.Phase `json:"phase"`
	Reason   string       `json:"reason,omitempty"`
	Backup   string       `json:"backup,omitempty"`
	Finished time.Time    `json:"finished_at,omitzero"`
}

type updatesView struct {
	Managed   bool          `json:"managed"` // an installed copy: a checkout is built by its developer
	Installed string        `json:"installed,omitempty"`
	Online    bool          `json:"online"`
	Status    update.Status `json:"status"`
	Offer     *offerView    `json:"offer"`
	Prepared  *preparedView `json:"prepared"`
	Pause     quietView     `json:"pause"`
	Previous  string        `json:"previous,omitempty"`
	Last      *lastView     `json:"last"`
	Error     string        `json:"error,omitempty"`
}

func (s *Server) handleUpdates(w http.ResponseWriter, _ *http.Request) {
	m := s.updates
	st, offer := m.Status()
	v := updatesView{Managed: m.Program != "", Installed: m.Installed(), Online: m.Online(), Status: st, Pause: s.quiet.view(), Previous: m.Previous()}
	if offer != nil {
		cost, err := m.Price(*offer)
		if err != nil {
			v.Error = err.Error()
		}
		v.Offer = &offerView{Version: offer.Version, Released: offer.Released, Changes: offer.Changes, Cost: cost}
	}
	switch j, ready := m.Prepared(); {
	case ready:
		v.Prepared = &preparedView{Kind: j.Kind, Version: j.To, Changes: j.Changes, Parts: len(j.Parts)}
	case j.Phase != "" && j.Phase != update.Ready && !j.Phase.Active():
		v.Last = &lastView{Kind: j.Kind, From: j.From, To: j.To, Phase: j.Phase, Reason: j.Reason, Backup: j.Backup, Finished: j.Finished}
	}
	writeJSON(w, http.StatusOK, v)
}

// handleUpdateFile takes an update from the disk of the buyer: for a computer without a network.
func (s *Server) handleUpdateFile(w http.ResponseWriter, r *http.Request) {
	if r.ContentLength > updateFile {
		writeErr(w, http.StatusRequestEntityTooLarge, errors.New("це завеликий файл, виберіть файл оновлення"))
		return
	}
	if err := s.updates.Import(http.MaxBytesReader(w, r.Body, updateFile)); err != nil {
		writeUpdateErr(w, err)
		return
	}
	s.handleUpdates(w, r)
}

// finishUpdate installs the parts the new version brings. Their files were loaded and their terms shown before the switch.
func (s *Server) finishUpdate() {
	j := update.ReadJournal(s.opts.Root)
	if j.Phase != update.Done || len(j.Parts) == 0 || s.setup == nil || s.setup.manager == nil {
		return
	}
	var ids []string
	for _, item := range s.setup.manager.Items() {
		if item.Condition == components.Outdated && slices.Contains(j.Parts, item.ID) {
			ids = append(ids, item.ID)
		}
	}
	if len(ids) == 0 {
		return
	}
	if err := s.setup.manager.Start(ids, false); err != nil {
		s.feed.add("error", "Компоненти нової версії не встановлено: "+err.Error())
		return
	}
	s.feed.add("info", "Встановлюю компоненти нової версії")
	go s.followSetup(s.setup.manager)
}

// closeUpdates ends a preparation: what has been loaded stays for the next start.
func (s *Server) closeUpdates() {
	s.unpause()
	s.updates.Cancel()
	s.updates.Wait()
}
