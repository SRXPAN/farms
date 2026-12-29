package server

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"farms/internal/db"
	"farms/internal/models"
)

func (s *Server) reviewNotesRoutes() {
	s.mux.HandleFunc("GET /api/variants/{id}/notes", s.handleGetReviewNotes)
	s.mux.HandleFunc("PUT /api/variants/{id}/notes", s.handleSaveReviewNotes)
	s.mux.HandleFunc("GET /api/variants/{id}/wave", s.handleReviewWave)
}

// contentRevision names what a person sees and hears. An approval or a post does not change it, so the bookmarks
// and phrases stay; a new text or a new montage does.
func contentRevision(v db.VariantView) string {
	sum := sha256.Sum256([]byte(v.ScriptJSON + "\x00" + v.RenderManifest))
	return fmt.Sprintf("c%x", sum[:12])
}

func (s *Server) reviewVideo(w http.ResponseWriter, r *http.Request) (db.VariantView, bool) {
	id := r.PathValue("id")
	if !models.IsValidSafeID(id) {
		invalid(w)
		return db.VariantView{}, false
	}
	v, err := s.opts.Store.GetVariantView(r.Context(), id)
	if err != nil {
		writeErr(w, http.StatusNotFound, errors.New("відео не знайдено"))
		return v, false
	}
	return v, true
}

func (s *Server) handleGetReviewNotes(w http.ResponseWriter, r *http.Request) {
	v, ok := s.reviewVideo(w, r)
	if !ok {
		return
	}
	now := contentRevision(v)
	note, found, err := s.opts.Store.GetVariantReviewNote(r.Context(), v.BrandID, v.ID, now)
	if err == nil && !found { // notes of 0.3.1 and older are kept under the time of the last change
		if note, found, err = s.opts.Store.GetVariantReviewNote(r.Context(), v.BrandID, v.ID, v.UpdatedAt); found {
			note.Revision, note.UpdatedAt = now, ""
		}
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, errors.New("не вдалося прочитати позначки"))
		return
	}
	if !found {
		note = db.VariantReviewNote{BrandID: v.BrandID, VariantID: v.ID, Revision: now, CuesJSON: "[]", BookmarksJSON: "[]", ChecksJSON: "[]"}
	}
	writeJSON(w, http.StatusOK, note)
}

// handleSaveReviewNotes keeps the notes of the shown revision. A newer video or a newer save elsewhere is a
// conflict: the person decides, nothing is written over.
func (s *Server) handleSaveReviewNotes(w http.ResponseWriter, r *http.Request) {
	v, ok := s.reviewVideo(w, r)
	if !ok {
		return
	}
	var body struct {
		Revision  string      `json:"revision"`
		Base      *string     `json:"base"` // updated_at of the notes on the screen, empty for the first save
		Cues      []reviewCue `json:"cues"`
		Bookmarks []int       `json:"bookmarks"`
		Checks    []bool      `json:"checks"`
	}
	if decodeJSON(r, &body) != nil {
		invalid(w)
		return
	}
	if body.Revision == "" || body.Base == nil {
		writeErr(w, http.StatusBadRequest, errors.New("позначки збережені без версії, відкрийте відео ще раз"))
		return
	}
	if err := checkNotes(body.Cues, body.Bookmarks, body.Checks); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	now := contentRevision(v)
	if body.Revision != now {
		writeErr(w, http.StatusConflict, errors.New("відео вже має нову редакцію, відкрийте його ще раз"))
		return
	}
	note := db.VariantReviewNote{BrandID: v.BrandID, VariantID: v.ID, Revision: now, CuesJSON: jsonList(body.Cues),
		BookmarksJSON: jsonList(body.Bookmarks), ChecksJSON: jsonList(body.Checks), UpdatedAt: time.Now().UTC().Format(time.RFC3339Nano)}
	err := s.opts.Store.SaveReviewNoteOver(r.Context(), note, *body.Base)
	if errors.Is(err, db.ErrNoteChanged) {
		writeErr(w, http.StatusConflict, errors.New("позначки цього відео вже змінили в іншому вікні"))
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, errors.New("не вдалося зберегти позначки"))
		return
	}
	writeJSON(w, http.StatusOK, note)
}

// handleReviewWave measures the sound of the finished video itself. Without a readable sound there are no peaks: that
// is an answer about the file, not a failed request.
func (s *Server) handleReviewWave(w http.ResponseWriter, r *http.Request) {
	v, ok := s.reviewVideo(w, r)
	if !ok {
		return
	}
	peaks, ms, err := s.audioPeaks(r.Context(), s.mediaPath(r.Context(), v, deref(v.VideoPath), "video.mp4"))
	if err != nil || len(peaks) == 0 {
		writeJSON(w, http.StatusOK, map[string]any{"peaks": []float64{}, "note": "Звук цього відео не вдалося прочитати"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"peaks": peaks, "duration_ms": ms})
}

type reviewCue struct {
	Start float64 `json:"start"`
	End   float64 `json:"end"`
	Text  string  `json:"text"`
}

const (
	maxCues    = 2000
	maxCueText = 1000
)

// checkNotes keeps only what the review itself can show again.
func checkNotes(cues []reviewCue, bookmarks []int, checks []bool) error {
	bad := errors.New("позначки мають хибний вигляд, відкрийте відео ще раз")
	if len(cues) > maxCues || len(bookmarks) > maxCues || (len(checks) != 0 && len(checks) != 3) {
		return bad
	}
	for _, c := range cues {
		// The decoder puts U+FFFD in place of broken bytes: such a text was never typed by a person.
		if c.Start < 0 || c.End < c.Start || utf8.RuneCountInString(c.Text) > maxCueText || strings.ContainsRune(c.Text, utf8.RuneError) {
			return bad
		}
	}
	for _, i := range bookmarks {
		if i < 0 || i >= max(len(cues), 1) {
			return bad
		}
	}
	return nil
}

func jsonList[T any](list []T) string {
	if len(list) == 0 {
		return "[]"
	}
	raw, _ := json.Marshal(list)
	return string(raw)
}
