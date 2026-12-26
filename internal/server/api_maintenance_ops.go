package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"farms/internal/backup"
	"farms/internal/db"
	"farms/internal/telegram"
)

func (s *Server) maintenanceOpsRoutes() {
	s.mux.HandleFunc("POST /api/maintenance/watchdog", s.handleWatchdogToggle)
	s.mux.HandleFunc("POST /api/maintenance/singbox", s.handleSingBoxToggle)
	s.mux.HandleFunc("POST /api/maintenance/telegram/test", s.handleTelegramTest)
	s.mux.HandleFunc("POST /api/maintenance/backup/open", s.handleBackupOpen)
	s.mux.HandleFunc("POST /api/maintenance/backup/restore", s.handleBackupRestore)
	s.mux.HandleFunc("GET /api/activity", s.handleActivity)
}

func (s *Server) handleWatchdogToggle(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Action string `json:"action"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	action := strings.ToLower(strings.TrimSpace(body.Action))
	if action != "start" && action != "stop" {
		writeErr(w, http.StatusBadRequest, errors.New("action має бути start або stop"))
		return
	}
	if err := s.setWatchdog(action == "start"); err != nil {
		writeErr(w, http.StatusConflict, err)
		return
	}
	if action == "start" {
		s.feed.add("info", "Watchdog запущено")
	} else {
		s.feed.add("info", "Watchdog зупинено")
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":       true,
		"watchdog": s.readWatchdogStatus(time.Now().UTC()),
	})
}

func (s *Server) setWatchdog(start bool) error {
	w := &s.watchdog
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return errors.New("сервер зупиняється")
	}
	if w.stop != nil {
		if start {
			return nil
		}
		w.stop()
		w.stop = nil
	}
	if !start {
		return s.writeWatchdogHeartbeat(time.Time{})
	}
	if err := s.writeWatchdogHeartbeat(time.Now().UTC()); err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		t := time.NewTicker(30 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				_ = s.writeWatchdogHeartbeat(time.Now().UTC())
			}
		}
	}()
	w.stop = func() { cancel(); wg.Wait() }
	return nil
}

func (s *Server) writeWatchdogHeartbeat(stamp time.Time) error {
	hbPath := filepath.Join(s.opts.Root, "logs", "watchdog_heartbeat.json")
	if err := os.MkdirAll(filepath.Dir(hbPath), 0o755); err != nil {
		return err
	}
	prev := s.readWatchdogStatus(time.Now().UTC())
	lastOK := ""
	pid := 0
	if !stamp.IsZero() {
		lastOK = stamp.Format(time.RFC3339Nano)
		pid = os.Getpid()
	}
	raw, _ := json.Marshal(map[string]any{
		"pid":         pid,
		"addr":        prev.Addr,
		"last_ok_utc": lastOK,
		"restarts":    prev.Restarts,
	})
	return os.WriteFile(hbPath, raw, 0o600)
}

func (s *Server) handleSingBoxToggle(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Action string `json:"action"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	action := strings.ToLower(strings.TrimSpace(body.Action))
	if action != "start" && action != "stop" {
		writeErr(w, http.StatusBadRequest, errors.New("action має бути start або stop"))
		return
	}
	if action == "stop" {
		s.stopSingBoxService()
		s.feed.add("info", "sing-box шлюз зупинено")
	} else {
		if err := s.refreshGateway(); err != nil {
			writeErr(w, http.StatusConflict, err)
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"singbox": s.singboxStatus(),
	})
}

func (s *Server) handleTelegramTest(w http.ResponseWriter, r *http.Request) {
	cfg, err := s.loadConfig()
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	bot := telegram.FromConfig(cfg)
	if bot.Status() == "вимкнено" || cfg.TelegramBotToken == "" || cfg.TelegramChatID == "" {
		writeErr(w, http.StatusBadRequest, errors.New("Telegram не налаштований (.env)"))
		return
	}
	// A diagnostic test must not replace the client used concurrently by the scheduler and digest.
	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	if err := bot.Send(ctx, "Frankenstein · тестове сповіщення працює"); err != nil {
		s.feed.add("warn", "Telegram тест: "+err.Error())
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	s.feed.add("info", "Telegram тест надіслано")
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": "Тестове сповіщення надіслано"})
}

func (s *Server) handleBackupOpen(w http.ResponseWriter, _ *http.Request) {
	dir := filepath.Join(s.opts.Root, "backups")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	if runtime.GOOS == "windows" {
		_ = exec.Command("explorer.exe", dir).Start()
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": "Відкрито папку backups"})
}

func (s *Server) handleBackupRestore(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name string `json:"name"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	name := strings.TrimSpace(body.Name)
	if name == "" || filepath.Base(name) != name {
		writeErr(w, http.StatusBadRequest, errors.New("некоректна назва бекапу"))
		return
	}
	if _, err := time.Parse("factory_20060102_150405.db", name); err != nil {
		writeErr(w, http.StatusBadRequest, errors.New("дозволені лише знімки factory_YYYYMMDD_HHMMSS.db"))
		return
	}
	if s.run.snapshot().Running {
		writeErr(w, http.StatusConflict, errors.New("спочатку дочекайтеся завершення конвеєра"))
		return
	}
	snapPath := filepath.Join(s.opts.Root, "backups", name)
	if _, err := os.Stat(snapPath); err != nil {
		writeErr(w, http.StatusNotFound, errors.New("файл бекапу не знайдено"))
		return
	}
	cfg, err := s.loadConfig()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	safety, err := backup.Create(r.Context(), s.opts.Store, s.opts.Root, cfg.BackupKeepCount+1)
	if err != nil && !errors.Is(err, db.ErrDaemonAlreadyRunning) {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	if err := s.opts.Store.RestoreFromSnapshot(r.Context(), snapPath); err != nil {
		writeErr(w, http.StatusUnprocessableEntity, err)
		return
	}
	s.invalidateStorage()
	s.feed.add("warn", "БД відновлено зі знімка "+name)
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":            true,
		"restored":      name,
		"safety_backup": filepath.Base(safety),
		"message":       "Відновлено з " + name,
	})
}

func (s *Server) handleActivity(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	q, err := s.opts.Store.PriorityQueue(ctx, 30)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	logs, _ := s.feed.after(0)
	if len(logs) > 15 {
		logs = logs[len(logs)-15:]
	}
	evRows, _ := s.opts.Store.ListRecentEvents(ctx, 0, 15)
	if logs == nil {
		logs = []feedItem{}
	}
	if evRows == nil {
		evRows = []db.EventRow{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"run": s.run.snapshot(),
		"queued": map[string]int{
			"sources": q.Breakdown["sources"],
			"produce": q.Breakdown["produce"],
			"publish": q.Breakdown["publish"],
			"total":   q.Total,
		},
		"review_count":    q.ReviewCount,
		"priority_counts": q.Counts,
		"logs":            logs,
		"events":          evRows,
	})
}
