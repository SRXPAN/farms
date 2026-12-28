package server

import (
	"context"
	"errors"
	"net/http"
	"path/filepath"
	"sync"
	"time"

	"farms/internal/components"
	"farms/internal/diskguard"
	"farms/internal/runner"
	"farms/internal/toolchain"
)

var (
	errCheckout = errors.New("це робоча копія, її програми встановлює розробник")
	errSetupRun = errors.New("триває робота з відео. Дочекайтеся завершення або зупиніть її")
)

// setupState is the installation of an installed copy. A checkout has none: its programs are never touched.
type setupState struct {
	manager *components.Manager
	broken  error // the signed list itself cannot be trusted

	mu      sync.Mutex
	trials  []toolchain.EncoderTrial
	testing bool
	checked time.Time // the last comparison of every byte
	busy    string    // the component being compared
}

// pcFacts are read once: the processor and the graphics card do not change while the program runs, the disk does.
type pcFacts struct {
	mu sync.Mutex
	pc *toolchain.PC
}

func (f *pcFacts) read(free uint64) toolchain.PC {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.pc == nil {
		pc := toolchain.ReadPC(free)
		f.pc = &pc
	}
	now := *f.pc
	now.Free = free
	return now
}

func (s *Server) openSetup() {
	if !components.Managed(s.opts.Root) {
		return
	}
	s.setup = &setupState{}
	s.setup.manager, s.setup.broken = components.Open(s.opts.Root)
	if s.setup.broken != nil {
		s.opts.Logger.Error("перелік компонентів", "err", s.setup.broken)
	}
}

func (s *Server) closeSetup() {
	if s.setup != nil && s.setup.manager != nil {
		s.setup.manager.Cancel()
		s.setup.manager.Wait()
	}
}

func (s *Server) setupRoutes() {
	s.mux.HandleFunc("GET /api/setup", s.handleSetup)
	s.mux.HandleFunc("POST /api/setup/plan", s.handleSetupPlan)
	s.mux.HandleFunc("POST /api/setup/install", s.handleSetupInstall)
	s.mux.HandleFunc("POST /api/setup/cancel", s.handleSetupCancel)
	s.mux.HandleFunc("POST /api/setup/verify", s.handleSetupVerify)
	s.mux.HandleFunc("POST /api/setup/encoders", s.handleSetupEncoders)
}

// setupPart is one component with its terms: everything a person sees before the download.
type setupPart struct {
	components.Item
	Title      string `json:"title"`
	Purpose    string `json:"purpose"`
	Version    string `json:"version"`
	Required   bool   `json:"required"`
	Language   string `json:"language,omitempty"`
	License    string `json:"license"`
	LicenseURL string `json:"license_url"`
	SourceURL  string `json:"source_url"`
	Notice     string `json:"notice,omitempty"`
	Download   int64  `json:"download_bytes"`
	Unpacked   int64  `json:"unpacked_bytes"`
}

type setupView struct {
	Managed     bool                     `json:"managed"`
	Complete    bool                     `json:"complete"`
	Release     string                   `json:"release,omitempty"`
	Error       string                   `json:"error,omitempty"`
	Parts       []setupPart              `json:"parts"`
	Job         *components.Job          `json:"job,omitempty"`
	PC          []toolchain.PCRow        `json:"pc"`
	Encoders    []toolchain.EncoderTrial `json:"encoders"`
	Testing     bool                     `json:"testing"`
	Recommended string                   `json:"recommended,omitempty"`
	Verifying   string                   `json:"verifying,omitempty"`
	Verified    time.Time                `json:"verified_at,omitzero"`
}

func (s *Server) handleSetup(w http.ResponseWriter, _ *http.Request) {
	view := setupView{Parts: []setupPart{}, PC: []toolchain.PCRow{}, Encoders: []toolchain.EncoderTrial{}}
	st := s.setup
	free, _ := diskguard.FreeBytes(s.opts.Root)
	view.PC = s.pc.read(free).Judge()
	if st == nil {
		view.Complete = true
		writeJSON(w, http.StatusOK, view)
		return
	}
	view.Managed = true
	st.mu.Lock()
	view.Encoders = append(view.Encoders, st.trials...)
	view.Testing, view.Verifying, view.Verified = st.testing, st.busy, st.checked
	st.mu.Unlock()
	view.Recommended = recommended(view.Encoders)
	if st.broken != nil {
		view.Error = st.broken.Error()
		writeJSON(w, http.StatusOK, view)
		return
	}
	job := st.manager.Status()
	view.Job, view.Complete = &job, st.manager.Complete()
	catalog := st.manager.Catalog()
	view.Release = catalog.Release
	for _, item := range st.manager.Items() {
		c, _ := catalog.Find(item.ID)
		view.Parts = append(view.Parts, setupPart{Item: item, Title: c.Title, Purpose: c.Purpose, Version: c.Version, Required: c.Required,
			Language: c.Language, License: c.License, LicenseURL: c.LicenseURL, SourceURL: c.SourceURL, Notice: c.Notice,
			Download: c.DownloadBytes(), Unpacked: c.UnpackedBytes})
	}
	writeJSON(w, http.StatusOK, view)
}

// recommended is the first encoder that has really made and played a file on this PC. Graphics cards come first: they
// leave the processor to the captions and the checks, FFMPEG_ENCODER=auto makes the same choice.
func recommended(trials []toolchain.EncoderTrial) string {
	for _, t := range trials {
		if t.OK {
			return t.Encoder
		}
	}
	return ""
}

// setupReady returns the manager or answers the request.
func (s *Server) setupReady(w http.ResponseWriter) *components.Manager {
	switch {
	case s.setup == nil:
		writeErr(w, http.StatusConflict, errCheckout)
	case s.setup.broken != nil:
		writeErr(w, http.StatusConflict, s.setup.broken)
	default:
		return s.setup.manager
	}
	return nil
}

type setupOrder struct {
	IDs      []string `json:"ids"`
	Repair   bool     `json:"repair"`
	Accepted bool     `json:"accepted"`
	Release  string   `json:"release"` // the list whose terms were on the screen
}

func (s *Server) handleSetupPlan(w http.ResponseWriter, r *http.Request) {
	var body setupOrder
	if decodeJSON(r, &body) != nil {
		invalid(w)
		return
	}
	m := s.setupReady(w)
	if m == nil {
		return
	}
	plan, err := m.PlanFor(body.IDs, body.Repair)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, plan)
}

func (s *Server) handleSetupInstall(w http.ResponseWriter, r *http.Request) {
	var body setupOrder
	if decodeJSON(r, &body) != nil {
		invalid(w)
		return
	}
	m := s.setupReady(w)
	if m == nil {
		return
	}
	if !body.Accepted || body.Release != m.Catalog().Release {
		writeErr(w, http.StatusBadRequest, errors.New("перегляньте умови компонентів і підтвердьте їх"))
		return
	}
	if s.run.snapshot().Running { // a program in use cannot be replaced
		writeErr(w, http.StatusConflict, errSetupRun)
		return
	}
	if err := m.Start(body.IDs, body.Repair); err != nil {
		code := http.StatusConflict
		if errors.Is(err, components.ErrNoSpace) {
			code = http.StatusInsufficientStorage
		}
		writeErr(w, code, err)
		return
	}
	s.feed.add("info", "Встановлення компонентів запущено")
	go s.followSetup(m)
	writeJSON(w, http.StatusAccepted, map[string]bool{"ok": true})
}

// followSetup reports the end and tries the encoders as soon as there is something to try them with.
func (s *Server) followSetup(m *components.Manager) {
	m.Wait()
	switch job := m.Status(); {
	case job.Canceled:
		s.feed.add("info", "Встановлення зупинено, завантажене збережено")
	case job.Error != "":
		s.opts.Logger.Error("встановлення компонентів", "id", job.ErrorID, "err", job.Detail)
		s.feed.add("error", "Встановлення: "+job.Error)
	default:
		s.feed.add("info", "Компоненти встановлено й перевірено")
		s.tryEncoders()
	}
}

func (s *Server) handleSetupCancel(w http.ResponseWriter, _ *http.Request) {
	if m := s.setupReady(w); m != nil {
		m.Cancel()
		writeJSON(w, http.StatusAccepted, map[string]bool{"ok": true})
	}
}

// handleSetupVerify compares installed files with the list byte by byte: all of them or one component.
func (s *Server) handleSetupVerify(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ID string `json:"id"`
	}
	if decodeJSON(r, &body) != nil {
		invalid(w)
		return
	}
	m := s.setupReady(w)
	if m == nil {
		return
	}
	var ids []string
	for _, item := range m.Items() {
		if (body.ID == "" || body.ID == item.ID) && item.Condition != components.Absent {
			ids = append(ids, item.ID)
		}
	}
	st := s.setup
	st.mu.Lock()
	defer st.mu.Unlock()
	switch {
	case len(ids) == 0:
		writeErr(w, http.StatusConflict, errors.New("ще нічого не встановлено"))
	case st.busy != "" || m.Status().Running:
		writeErr(w, http.StatusConflict, components.ErrBusy)
	default:
		st.busy = ids[0]
		go func() {
			for _, id := range ids {
				st.mu.Lock()
				st.busy = id
				st.mu.Unlock()
				_, _ = m.Verify(id)
			}
			st.mu.Lock()
			st.busy, st.checked = "", time.Now().UTC()
			st.mu.Unlock()
		}()
		writeJSON(w, http.StatusAccepted, map[string]bool{"ok": true})
	}
}

func (s *Server) handleSetupEncoders(w http.ResponseWriter, _ *http.Request) {
	if s.setupReady(w) == nil {
		return
	}
	if s.run.snapshot().Running {
		writeErr(w, http.StatusConflict, errSetupRun)
		return
	}
	go s.tryEncoders()
	writeJSON(w, http.StatusAccepted, map[string]bool{"ok": true})
}

func (s *Server) tryEncoders() {
	st := s.setup
	st.mu.Lock()
	if st.testing {
		st.mu.Unlock()
		return
	}
	st.testing = true
	st.mu.Unlock()
	gpus := s.pc.read(0).GPUs
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	trials := toolchain.TryEncoders(ctx, gpus, filepath.Join(s.opts.Root, "temp", "setup"), toolchain.ProbeDeps{})
	st.mu.Lock()
	st.testing, st.trials = false, trials
	st.mu.Unlock()
}

// partsMissing answers a request that needs a component which is not installed.
func (s *Server) partsMissing(w http.ResponseWriter, err error) bool {
	missing := runner.IsMissingPart(err)
	if missing == nil {
		missing = components.MissingBase(s.opts.Root)
	}
	if missing == nil {
		return false
	}
	writeErr(w, http.StatusConflict, missing)
	return true
}
