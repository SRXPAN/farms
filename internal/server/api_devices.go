package server

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"farms/internal/config"
	"farms/internal/db"
	"farms/internal/devices"
	"farms/internal/models"
)

func (s *Server) deviceRoutes() {
	s.mux.HandleFunc("GET /api/devices", s.handleDevicesList)
	s.mux.HandleFunc("POST /api/devices/scan", s.handleDevicesScan)
	s.mux.HandleFunc("PUT /api/devices/{id}", s.handleDeviceUpdate)
	s.mux.HandleFunc("POST /api/devices/{id}/dump", s.handleDeviceDump)
	s.mux.HandleFunc("POST /api/devices/{id}/screen", s.handleDeviceScreen)
	s.mux.HandleFunc("GET /media/devices/{id}", s.handleDeviceScreenshot)
}

func (s *Server) deviceService() *devices.Service {
	cfg, _ := s.loadConfig()
	return &devices.Service{
		Root:    s.opts.Root,
		Store:   s.opts.Store,
		Config:  cfg,
		Bot:     s.bot,
		Execute: s.devExec,
	}
}

func deviceToolHint(adbOK, scrcpyOK bool) string {
	switch {
	case !adbOK && !scrcpyOK:
		return "ADB та scrcpy не встановлено. Додайте Android platform-tools та scrcpy у PATH або вкажіть ADB_PATH / SCRCPY_PATH у .env."
	case !adbOK:
		return "ADB не знайдено. Додайте Android platform-tools у PATH або ADB_PATH у .env для роботи з телефонами."
	case !scrcpyOK:
		return "scrcpy не знайдено — перегляд екрана на ПК недоступний (додайте scrcpy у PATH або SCRCPY_PATH у .env)."
	default:
		return ""
	}
}

func (s *Server) handleDevicesList(w http.ResponseWriter, r *http.Request) {
	devs, err := s.opts.Store.ListDevices(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	cfg, err := s.loadConfig()
	if err != nil {
		cfg = config.Config{}
	}
	adbPath, scrcpyPath := devices.ToolAvailability(s.opts.Root, cfg)
	adbOK := adbPath != "" || s.devExec != nil
	scrcpyOK := scrcpyPath != ""
	writeJSON(w, http.StatusOK, map[string]any{
		"devices":          nonNil(devs),
		"adb_available":    adbOK,
		"scrcpy_available": scrcpyOK,
		"hint":             deviceToolHint(adbOK, scrcpyOK),
	})
}

func (s *Server) handleDevicesScan(w http.ResponseWriter, r *http.Request) {
	if _, err := s.deviceService().Scan(r.Context()); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	devs, err := s.opts.Store.ListDevices(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	s.feed.add("info", fmt.Sprintf("ADB scan: оновлено пристроїв (%d)", len(devs)))
	writeJSON(w, http.StatusOK, map[string]any{"devices": nonNil(devs)})
}

func (s *Server) handleDeviceUpdate(w http.ResponseWriter, r *http.Request) {
	var body db.DeviceMetaUpdate
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	dev, err := s.opts.Store.UpdateDeviceMeta(r.Context(), r.PathValue("id"), body, time.Now())
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	s.feed.add("info", "Оновлено пристрій "+dev.Label+" ("+dev.Status+")")
	writeJSON(w, http.StatusOK, dev)
}

func (s *Server) handleDeviceDump(w http.ResponseWriter, r *http.Request) {
	res, err := s.deviceService().DumpUI(r.Context(), r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	s.feed.add("info", "UI Dump збережено для "+res.Serial)
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleDeviceScreen(w http.ResponseWriter, r *http.Request) {
	dev, err := s.opts.Store.GetDevice(r.Context(), r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusNotFound, errors.New("пристрій не знайдено"))
		return
	}
	cfg, _ := s.loadConfig()
	if err := devices.OpenScreen(r.Context(), s.opts.Root, cfg, dev.Serial); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"serial": dev.Serial, "status": "LAUNCHED"})
}

func (s *Server) handleDeviceScreenshot(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !models.IsValidSafeID(id) {
		http.NotFound(w, r)
		return
	}
	dev, err := s.opts.Store.GetDevice(r.Context(), id)
	if err != nil || strings.TrimSpace(dev.LastScreenshot) == "" {
		http.NotFound(w, r)
		return
	}
	path := s.screenshotPath(dev.LastScreenshot)
	if path == "" {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "image/png")
	http.ServeFile(w, r, path)
}

// A stale database entry must not turn a missing device image into a failing browser request.
func (s *Server) screenshotPath(last string) string {
	dir, err := filepath.EvalSymlinks(filepath.Join(s.opts.Root, "logs", "devices"))
	path, e := filepath.EvalSymlinks(last)
	if err != nil || e != nil || !strings.EqualFold(filepath.Dir(path), dir) || !strings.EqualFold(filepath.Ext(path), ".png") {
		return ""
	}
	st, err := os.Stat(path)
	if err != nil || !st.Mode().IsRegular() || st.Size() == 0 {
		return ""
	}
	return path
}
