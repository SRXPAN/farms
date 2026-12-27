package server

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"farms/internal/db"
	"farms/internal/models"
	"farms/internal/pipeline"
	"farms/internal/rights"
)

// The footage of a video: what each scene shows and why, how much of it is really there and who allowed
// to use it.

func (s *Server) footageRoutes() {
	s.mux.HandleFunc("GET /api/topics/{id}/footage", s.handleFootage)
	s.mux.HandleFunc("GET /api/shots/{id}/rights", s.handleShotRights)
	s.mux.HandleFunc("PUT /api/shots/{id}/rights", s.handleShotRightsSave)
	s.mux.HandleFunc("GET /api/studio/script/footage", s.handleScene)
	s.mux.HandleFunc("PUT /api/studio/script/footage", s.handleScenePick)
	s.mux.HandleFunc("POST /api/studio/script/footage/find", s.handleSceneFind)
}

func (s *Server) handleFootage(w http.ResponseWriter, r *http.Request) {
	t, err := s.opts.Store.GetTopic(r.Context(), r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusNotFound, errors.New("тему не знайдено"))
		return
	}
	report, err := pipeline.ReadFootage(r.Context(), s.opts.Store, s.opts.Root, t)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, errors.New("не вдалося порахувати кадри"))
		return
	}
	writeJSON(w, http.StatusOK, report)
}

type rightsView struct {
	Permit    rights.Permit `json:"permit"`
	Grant     *rights.Grant `json:"grant"`
	License   string        `json:"license"`
	Author    string        `json:"author"`
	Shots     int           `json:"shots"` // the decision covers the whole source
	Platforms []string      `json:"platforms"`
	Kinds     [][2]string   `json:"kinds"`
}

func (s *Server) shotRights(ctx context.Context, id string) (rightsView, string, error) {
	var out rightsView
	sh, err := s.opts.Store.GetTopicShot(ctx, id)
	if err != nil {
		return out, "", err
	}
	t, err := s.opts.Store.GetTopic(ctx, sh.TopicID)
	if err != nil {
		return out, "", err
	}
	grants, err := s.opts.Store.FootageGrants(ctx, t.BrandID)
	if err != nil {
		return out, "", err
	}
	if out.Platforms, err = s.opts.Store.BrandPlatforms(ctx, t.BrandID); err != nil {
		return out, "", err
	}
	list, err := s.opts.Store.ListTopicShots(ctx, t.ID)
	if err != nil {
		return out, "", err
	}
	for _, other := range list {
		if other.RightsKey() == sh.RightsKey() {
			out.Shots++
		}
	}
	if g, ok := grants[sh.RightsKey()]; ok {
		out.Grant = &g
	}
	out.Permit, out.License, out.Author, out.Kinds, out.Platforms = sh.Permit(grants), sh.License, sh.Author, rights.Kinds(), nonNil(out.Platforms)
	return out, t.ID, nil
}

func (s *Server) handleShotRights(w http.ResponseWriter, r *http.Request) {
	v, _, err := s.shotRights(r.Context(), r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusNotFound, errors.New("кадр не знайдено"))
		return
	}
	writeJSON(w, http.StatusOK, v)
}

// handleShotRightsSave records who allowed the source, withdraws the permission, or with an empty kind
// returns to the terms of the page.
func (s *Server) handleShotRightsSave(w http.ResponseWriter, r *http.Request) {
	var g rights.Grant
	if err := decodeJSON(r, &g); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	id := r.PathValue("id")
	v, topic, err := s.shotRights(r.Context(), id)
	if err != nil {
		writeErr(w, http.StatusNotFound, errors.New("кадр не знайдено"))
		return
	}
	grant := &g
	if g.Kind == "" {
		grant = nil
	} else if err := g.Check(v.Platforms); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if err := s.opts.Store.SetFootageGrant(r.Context(), id, grant, time.Now()); err != nil {
		writeErr(w, http.StatusInternalServerError, errors.New("не вдалося зберегти права"))
		return
	}
	s.feed.add("info", "Оновлено права на джерело кадрів у темі "+topic)
	if v, _, err = s.shotRights(r.Context(), id); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

func (s *Server) handleScene(w http.ResponseWriter, r *http.Request) {
	id, scene := r.URL.Query().Get("variant"), 0
	if n, err := strconv.Atoi(r.URL.Query().Get("scene")); err == nil {
		scene = n
	}
	if !models.IsValidSafeID(id) || scene < 1 {
		invalid(w)
		return
	}
	view, err := pipeline.OpenScene(r.Context(), s.opts.Store, s.opts.Root, id, scene)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	shots := make([]string, 0, len(view.Choices)+1)
	for _, c := range view.Choices {
		shots = append(shots, c.ShotID)
	}
	if view.Pick != nil {
		shots = append(shots, view.Pick.Shot)
	}
	media, err := s.shotMedia(r.Context(), shots)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, struct {
		pipeline.SceneView
		Media map[string]choiceMedia `json:"media"`
	}{view, media})
}

type sceneOrder struct {
	VariantID string `json:"variant_id"`
	Revision  string `json:"revision"`
	Scene     int    `json:"scene"`
	ShotID    string `json:"shot_id"`
	Own       bool   `json:"own"` // a record of the event itself, not an illustration
}

func (o sceneOrder) valid() bool {
	return models.IsValidSafeID(o.VariantID) && o.Revision != "" && o.Scene > 0
}

// handleScenePick changes the shot of one scene. The text, its approval and the voice are not touched.
func (s *Server) handleScenePick(w http.ResponseWriter, r *http.Request) {
	var o sceneOrder
	if decodeJSON(r, &o) != nil || !o.valid() || !models.IsValidSafeID(o.ShotID) {
		invalid(w)
		return
	}
	// A search or a render works with the same scenes.
	lock, err := db.AcquireDaemonLock(db.StageLockPath(s.opts.LockPath, db.StageProduce))
	if err != nil {
		writeErr(w, http.StatusConflict, errors.New("дочекайтеся завершення виробництва"))
		return
	}
	defer lock.Release()
	if err := pipeline.PickShot(r.Context(), s.opts.Store, s.opts.Root, o.VariantID, o.Revision, o.Scene, o.ShotID, o.Own, time.Now()); err != nil {
		writeErr(w, scriptStatus(err), err)
		return
	}
	s.feed.add("info", "Замінено кадр сцени "+strconv.Itoa(o.Scene)+" у варіанті "+o.VariantID)
	writeJSON(w, http.StatusOK, map[string]any{"variant_id": o.VariantID, "scene": o.Scene})
}

func (s *Server) handleSceneFind(w http.ResponseWriter, r *http.Request) {
	var o sceneOrder
	if decodeJSON(r, &o) != nil || !o.valid() {
		invalid(w)
		return
	}
	v, err := s.opts.Store.GetVariantView(r.Context(), o.VariantID)
	if err != nil {
		writeErr(w, http.StatusNotFound, errors.New("сценарій не знайдено"))
		return
	}
	if pipeline.StoryRevision(v) != o.Revision {
		writeErr(w, http.StatusConflict, pipeline.ErrScriptChanged)
		return
	}
	opts, err := s.passOptions(true, false)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	snap, err := s.startJob("Scout сцени "+strconv.Itoa(o.Scene)+" · "+v.ID, false, func(ctx context.Context) (*pipeline.RunSummary, string, error) {
		found, err := pipeline.FindShots(ctx, opts, v.ID, o.Revision, o.Scene)
		return nil, "нових планів: " + strconv.Itoa(found), err
	})
	respondJob(w, snap, err)
}

// ownFootage is the promise of the author given together with an upload.
func (s *Server) ownFootage(ctx context.Context, r *http.Request, shotID string) error {
	if !slices.Contains([]string{"1", "true"}, strings.TrimSpace(r.FormValue("own"))) {
		return nil
	}
	return s.opts.Store.SetFootageGrant(ctx, shotID, &rights.Grant{Kind: rights.Own}, time.Now())
}
