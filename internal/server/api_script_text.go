package server

import (
	"net/http"
	"time"

	"farms/internal/db"
	"farms/internal/editorial"
	"farms/internal/models"
	"farms/internal/monetize"
	"farms/internal/pipeline"
)

// The part of the node «Сценарій» about texts written before their footage.

func presetViewOf(p monetize.Preset) presetView {
	return presetView{p.ID, p.TargetSec, [2]int{p.MinWords, p.MaxWords}, [2]int{p.MinScenes, p.MaxScenes},
		[2]float64{p.MinVideoSec, p.MaxVideoSec}, [2]int{p.AcceptMinWords, p.AcceptMaxWords}, [2]int{p.AcceptMinScenes, p.AcceptMaxScenes}, p.MinShots}
}

type genreView struct {
	ID    string   `json:"id"`
	Title string   `json:"title"`
	Note  string   `json:"note"`
	Steps []string `json:"steps"`
	Needs bool     `json:"needs_evidence"`
}

func genreViews() []genreView {
	var out []genreView
	for _, g := range editorial.Genres() {
		v := genreView{ID: g.ID, Title: g.Title, Note: g.Note, Needs: g.NeedsEvidence}
		for _, r := range g.Roles {
			v.Steps = append(v.Steps, r.Title)
		}
		out = append(out, v)
	}
	return out
}

// orderPreset accepts a platform preset or the length that follows the material.
func orderPreset(id string) bool {
	return id == "" || id == editorial.ByContent || monetize.PresetFor(id).ID == id
}

// handleScriptRestore brings back the version from before the edits nobody has approved.
func (s *Server) handleScriptRestore(w http.ResponseWriter, r *http.Request) {
	var body struct {
		VariantID string `json:"variant_id"`
		Revision  string `json:"revision"`
	}
	if decodeJSON(r, &body) != nil || !models.IsValidSafeID(body.VariantID) {
		invalid(w)
		return
	}
	if err := pipeline.RestoreScript(r.Context(), s.opts.Store, s.opts.Root, body.VariantID, body.Revision, time.Now()); err != nil {
		writeErr(w, scriptStatus(err), err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"variant_id": body.VariantID})
}

// startStory is one launch of the new route for a topic that exists.
func (s *Server) startStory(w http.ResponseWriter, r *http.Request, opts pipeline.PassOptions, t db.Topic, o pipeline.StoryOrder) {
	if o.Count < 1 || o.Count > pipeline.MaxOrderVideos || !orderPreset(o.Preset) {
		invalid(w)
		return
	}
	if err := pipeline.CheckOrder(r.Context(), s.opts.Store, t.ID, o); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	snap, err := s.startOrder(opts, t, o)
	respondJob(w, snap, err)
}
