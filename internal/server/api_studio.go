package server

import (
	"context"
	"errors"
	"net/http"
	"slices"

	"farms/internal/db"
	"farms/internal/models"
)

// Node Studio: the full-screen settings of one canvas node. A read joins settings that already
// live elsewhere (brand policy, media toggles, account limits, device proxy) with the studio table
// of 0017, plus the real artefacts a graphic needs: waveform peaks, shot hash distances, QC
// measurements, ramp-up steps. Everything the canvas already loads stays in the canvas data.

// studioTypes are the node kinds that have a studio. The canvas maps its cards onto them.
var studioTypes = []string{"sources", "scout", "script", "voice", "render", "qc", "channel", "phone", "analytics"}

func (s *Server) studioRoutes() {
	s.producerInsightsRoutes()
	s.mux.HandleFunc("GET /api/brands/{id}/producer-trials", s.producerTrials)
	s.mux.HandleFunc("POST /api/brands/{id}/producer-trials", s.producerTrials)
	s.mux.HandleFunc("POST /api/brands/{id}/producer-orders", s.producerOrders)
	s.mux.HandleFunc("POST /api/brands/{id}/producer-orders/{order}/write", s.producerOrders)
	s.mux.HandleFunc("DELETE /api/brands/{id}/producer-orders/{order}", s.producerOrders)
	s.mux.HandleFunc("GET /api/brands/{id}/producer-plan", s.producerPlan)
	s.mux.HandleFunc("PUT /api/brands/{id}/producer-plan", s.producerPlan)
	s.mux.HandleFunc("GET /api/brands/{id}/producer-review", s.producerReview)
	s.mux.HandleFunc("GET /api/brands/{id}/producer-memory", s.producerMemory)
	s.mux.HandleFunc("PUT /api/brands/{id}/producer-memory", s.producerMemory)
	s.mux.HandleFunc("GET /api/brands/{id}/producer-goal", s.producerGoal)
	s.mux.HandleFunc("PUT /api/brands/{id}/producer-goal", s.producerGoal)
	s.mux.HandleFunc("GET /api/studio/node", s.handleStudioNode)
	s.mux.HandleFunc("PUT /api/studio/node/settings", s.handleStudioSettings)
	s.mux.HandleFunc("POST /api/studio/tts-preview", s.handleTTSPreview)
	s.mux.HandleFunc("POST /api/studio/test-node", s.handleStudioTest)
	s.mux.HandleFunc("GET /media/studio/{kind}/{id}", s.handleStudioAudio)
	s.studioU2Routes()
	s.footageRoutes()
	s.studioU3Routes()
	s.deleteRoutes()
	s.mascotRoutes()
	s.stageRoutes()
	s.studioVoiceRoutes()
	s.verdictRoutes()
}

type studioBrandRef struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Language string `json:"language"`
	Active   bool   `json:"active"`
}

// studioNode is the one response shape of every studio. Settings is what PUT accepts back.
type studioNode struct {
	Type     string           `json:"type"`
	ID       string           `json:"id,omitempty"`
	BrandID  string           `json:"brand_id"`
	Brands   []studioBrandRef `json:"brands"`
	Settings any              `json:"settings"`
	Caps     map[string]any   `json:"capabilities"`
	Input    map[string]any   `json:"input"`
	Output   map[string]any   `json:"output"`
}

// studioScope is the resolved target of a studio request.
type studioScope struct {
	Type, ID string
	Brand    db.Brand // zero when the farm has no brand yet
	Brands   []db.Brand
}

var errStudioType = errors.New("невідомий тип ноди")

// scope resolves the brand of a request. Brand-wide studios take the requested brand, otherwise
// the first active one. A channel always belongs to the brand of its account.
func (s *Server) studioScope(ctx context.Context, kind, id, brandID string) (studioScope, error) {
	sc := studioScope{Type: kind, ID: id}
	if !slices.Contains(studioTypes, kind) {
		return sc, errStudioType
	}
	if id != "" && !models.IsValidSafeID(id) || brandID != "" && !models.IsValidSafeID(brandID) {
		return sc, errors.New("некоректний ідентифікатор")
	}
	brands, err := s.opts.Store.ListBrands(ctx)
	if err != nil {
		return sc, err
	}
	sc.Brands = brands
	switch kind {
	case "channel":
		accounts, err := s.opts.Store.ListAccounts(ctx, "")
		if err != nil {
			return sc, err
		}
		i := slices.IndexFunc(accounts, func(a db.PlatformAccount) bool { return a.ID == id })
		if i < 0 {
			return sc, errNotFound("канал не знайдено")
		}
		brandID = accounts[i].BrandID
	case "phone":
		if _, err := s.opts.Store.GetDevice(ctx, id); err != nil {
			return sc, errNotFound("пристрій не знайдено")
		}
	}
	pick := slices.IndexFunc(brands, func(b db.Brand) bool { return b.ID == brandID })
	if pick < 0 && brandID != "" && kind != "phone" {
		return sc, errNotFound("бренд не знайдено")
	}
	if pick < 0 {
		pick = slices.IndexFunc(brands, func(b db.Brand) bool { return b.Status == "ACTIVE" })
	}
	if pick < 0 && len(brands) > 0 {
		pick = 0
	}
	if pick >= 0 {
		sc.Brand = brands[pick]
	}
	return sc, nil
}

type notFoundError string

func (e notFoundError) Error() string { return string(e) }
func errNotFound(msg string) error    { return notFoundError(msg) }

func studioStatus(err error) int {
	var nf notFoundError
	if errors.As(err, &nf) {
		return http.StatusNotFound
	}
	return http.StatusBadRequest
}

func (s *Server) handleStudioNode(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	sc, err := s.studioScope(r.Context(), q.Get("type"), q.Get("id"), q.Get("brand"))
	if err != nil {
		writeErr(w, studioStatus(err), err)
		return
	}
	out := studioNode{Type: sc.Type, ID: sc.ID, BrandID: sc.Brand.ID, Brands: make([]studioBrandRef, len(sc.Brands)), Caps: map[string]any{}}
	for i, b := range sc.Brands {
		out.Brands[i] = studioBrandRef{b.ID, b.Name, b.Language, b.Status == "ACTIVE"}
	}
	if err := s.buildStudio(r.Context(), sc, q.Get("topic"), q.Get("variant"), &out); err != nil {
		writeErr(w, studioStatus(err), err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// buildStudio keeps inputs and results separate without duplicating media arrays.
func (s *Server) buildStudio(ctx context.Context, sc studioScope, topic, variant string, out *studioNode) error {
	if topic != "" && !models.IsValidSafeID(topic) || variant != "" && !models.IsValidSafeID(variant) {
		return errors.New("некоректний ідентифікатор")
	}
	switch sc.Type {
	case "sources":
		return s.studioSources(ctx, sc, out)
	case "scout":
		return s.studioScout(ctx, sc, topic, out)
	case "script":
		return s.studioScript(ctx, sc, out)
	case "voice":
		return s.studioVoice(ctx, sc, out)
	case "render":
		return s.studioRender(ctx, sc, out)
	case "qc":
		return s.studioQC(ctx, sc, variant, out)
	case "channel":
		return s.studioChannel(ctx, sc, out)
	case "phone":
		return s.studioPhone(ctx, sc, out)
	case "analytics":
		return s.studioAnalytics(ctx, sc, out)
	}
	return errStudioType
}

// brandVariants returns the newest variants of a brand, most recently changed first.
func (s *Server) brandVariants(ctx context.Context, brandID string, keep func(db.VariantView) bool, limit int) ([]db.VariantView, error) {
	if brandID == "" {
		return nil, nil
	}
	list, err := s.opts.Store.StudioVariants(ctx, brandID)
	if err != nil {
		return nil, err
	}
	out := make([]db.VariantView, 0, limit)
	for _, v := range list {
		if keep == nil || keep(v) {
			out = append(out, v)
			if len(out) >= limit {
				break
			}
		}
	}
	return out, nil
}

func cmpString(a, b string) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}
