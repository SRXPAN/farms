package server

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"farms/internal/allocator"
	"farms/internal/db"
	"farms/internal/regions"
)

func (s *Server) allocatorRoutes() {
	s.mux.HandleFunc("GET /api/allocator/state", s.allocationState)
	s.mux.HandleFunc("PUT /api/allocator/mode", s.allocationMode)
	s.mux.HandleFunc("PUT /api/allocator/regions/{code}", s.allocationRegion)
	s.mux.HandleFunc("PUT /api/channels/{id}/allocation", s.allocationChannel)
	s.mux.HandleFunc("POST /api/allocator/preview", s.allocationState)
	s.mux.HandleFunc("POST /api/allocator/apply", s.allocationApply)
}

type allocationView struct {
	db.AllocationPlan
	Planned []regions.Region        `json:"planned"`
	History []db.AllocationDecision `json:"history"`
}

func (s *Server) allocatorService() (allocator.Service, error) {
	cfg, err := s.loadConfig()
	if err != nil {
		return allocator.Service{}, errors.New("файл налаштувань не читається")
	}
	return allocator.Service{Store: s.opts.Store, DefaultMode: cfg.AllocatorMode}, nil
}

func allocationRequest(w http.ResponseWriter, r *http.Request) bool {
	if r.Method != http.MethodPost || r.ContentLength == 0 {
		return true
	}
	var payload *struct{}
	if decodeJSON(r, &payload) != nil || payload == nil {
		writeErr(w, 400, errors.New("для розрахунку потрібен порожній об’єкт"))
		return false
	}
	return true
}

func (s *Server) allocationState(w http.ResponseWriter, r *http.Request) {
	if !allocationRequest(w, r) {
		return
	}
	svc, err := s.allocatorService()
	if err != nil {
		writeErr(w, 400, err)
		return
	}
	var v allocationView
	v.AllocationPlan, err = svc.Preview(r.Context())
	if err == nil {
		v.History, err = s.opts.Store.AllocatorHistory(r.Context(), 40)
	}
	if err != nil {
		writeErr(w, 500, err)
		return
	}
	for _, reg := range regions.All() {
		if reg.Status == "planned" {
			v.Planned = append(v.Planned, reg)
		}
	}
	writeJSON(w, 200, v)
}

// Recalculate under the writer lock. The client cannot submit a stale or fabricated plan.
func (s *Server) allocationApply(w http.ResponseWriter, r *http.Request) {
	if !allocationRequest(w, r) {
		return
	}
	svc, err := s.allocatorService()
	if err != nil {
		writeErr(w, 400, err)
		return
	}
	plan, err := svc.Apply(r.Context())
	if err != nil {
		writeErr(w, 500, err)
		return
	}
	writeJSON(w, 200, plan)
}

func (s *Server) allocationMode(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Mode string `json:"mode"`
	}
	err := decodeJSON(r, &req)
	if err == nil {
		err = s.opts.Store.SetAllocatorMode(r.Context(), req.Mode, time.Now())
	}
	allocationResult(w, req, err)
}

func allocationResult(w http.ResponseWriter, value any, err error) {
	if errors.Is(err, sql.ErrNoRows) {
		writeErr(w, 404, errors.New("регіон або канал недоступний"))
		return
	}
	if err != nil {
		writeErr(w, 400, err)
		return
	}
	writeJSON(w, 200, value)
}

// Each PUT edits only the submitted fields of a freshly read row, never the surrounding form.
type allocationPatch map[string]json.RawMessage

func (p allocationPatch) apply(fields map[string]any) error {
	if len(p) == 0 {
		return errors.New("вкажіть зміни")
	}
	for key, raw := range p {
		dst, ok := fields[key]
		if !ok {
			return errors.New("невідоме поле розподілу")
		}
		if string(raw) == "null" {
			if key != "lock_daily_limit" && key != "lock_format_sec" {
				return errors.New("значення обов’язкове")
			}
			raw = json.RawMessage("0")
		}
		if err := json.Unmarshal(raw, dst); err != nil {
			return errors.New("невірний тип поля розподілу")
		}
	}
	return nil
}

func (s *Server) allocationRegion(w http.ResponseWriter, r *http.Request) {
	var p allocationPatch
	if err := decodeJSON(r, &p); err != nil {
		writeErr(w, 400, err)
		return
	}
	v, err := s.opts.Store.EditRegion(r.Context(), r.PathValue("code"), time.Now(), func(reg *db.RegionPolicy) error {
		return p.apply(map[string]any{
			"enabled": &reg.Enabled, "mode": &reg.Mode, "manual_weight_pct": &reg.ManualWeightPct,
			"min_daily_posts": &reg.MinDailyPosts, "max_daily_posts": &reg.MaxDailyPosts,
			"default_tiktok_format": &reg.DefaultTikTokFormat, "default_shorts_format": &reg.DefaultShortsFormat,
			"auto_replicate_from": &reg.AutoReplicateFrom,
		})
	})
	allocationResult(w, v, err)
}

func (s *Server) allocationChannel(w http.ResponseWriter, r *http.Request) {
	var p allocationPatch
	if err := decodeJSON(r, &p); err != nil {
		writeErr(w, 400, err)
		return
	}
	cfg, err := s.loadConfig()
	if err != nil {
		writeErr(w, 400, errors.New("файл налаштувань не читається"))
		return
	}
	_, err = s.opts.Store.EditChannelAllocation(r.Context(), r.PathValue("id"), time.Now(), func(a *db.ChannelAllocation) error {
		return p.apply(map[string]any{"region_code": &a.RegionCode, "allocation_mode": &a.AllocationMode,
			"lock_daily_limit": &a.LockDailyLimit, "lock_format_sec": &a.LockFormatSec})
	})
	if err != nil {
		allocationResult(w, nil, err)
		return
	}
	v, err := s.opts.Store.ChannelQuota(r.Context(), r.PathValue("id"), cfg.AllocatorMode)
	allocationResult(w, v, err)
}
