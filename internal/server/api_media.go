package server

import (
	"errors"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"farms/internal/connect"
)

// searchable are the sources with a trial search. Commons needs no key, so it is always connected.
var searchable = []string{"stocks:pexels", "stocks:pixabay", "stocks:commons", "research"}

// alwaysOn is a source without a key and without a switch of its own: a brand decides in «Пошук кадрів».
const alwaysOn = "stocks:commons"

// searches keeps the answers of Pixabay for a day, as its rules ask. The key is no part of them.
type searches struct {
	mu   sync.Mutex
	kept map[string]searchReply
}

type searchReply struct {
	Items  []connect.Found `json:"items"`
	Kind   connect.Kind    `json:"kind"`
	Detail string          `json:"detail"`
	at     time.Time
}

func (c *searches) find(key string, now time.Time) (searchReply, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	got, ok := c.kept[key]
	return got, ok && now.Sub(got.at) < 24*time.Hour
}

func (c *searches) keep(key string, reply searchReply, now time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.kept == nil || len(c.kept) > 200 {
		c.kept = map[string]searchReply{}
	}
	reply.at = now
	c.kept[key] = reply
}

// handleIntegrationsSearch shows what a source really gives: the origin, the author and the terms of every result.
func (s *Server) handleIntegrationsSearch(w http.ResponseWriter, r *http.Request) {
	var body struct {
		saveRequest
		Query string `json:"query"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	protectSecrets(body.Values)
	query := strings.Join(strings.Fields(body.Query), " ")
	if n := utf8.RuneCountInString(query); n < 2 || n > 100 {
		writeErr(w, http.StatusBadRequest, errors.New("впишіть від 2 до 100 символів"))
		return
	}
	if !slices.Contains(searchable, body.Check) {
		writeErr(w, http.StatusBadRequest, errUnknownModule)
		return
	}
	now, next, changes, err := s.candidate(body.saveRequest, integrationKeys[body.Check])
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if !connected(next, body.Check) {
		writeErr(w, http.StatusConflict, errors.New("спершу вставте ключ"))
		return
	}
	key := body.Check + "\n" + strings.ToLower(query)
	if kept, ok := s.searches.find(key, time.Now()); ok && len(changes) == 0 {
		writeJSON(w, http.StatusOK, kept)
		return
	}
	items, got := s.prober.Search(r.Context(), next, body.Check, query)
	if len(changes) == 0 {
		s.remember(r.Context(), body.Check, got)
	}
	if got.Kind != connect.OK {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"error": got.Detail, "kind": got.Kind, "kept": connected(now, body.Check)})
		return
	}
	reply := searchReply{Items: items, Kind: got.Kind, Detail: got.Detail}
	if body.Check == "stocks:pixabay" {
		s.searches.keep(key, reply, time.Now())
	}
	writeJSON(w, http.StatusOK, reply)
}
