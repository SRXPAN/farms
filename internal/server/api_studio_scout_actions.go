package server

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"farms/internal/db"
	"farms/internal/models"
	"farms/internal/pipeline"
)

func (s *Server) handleShotsClearRejected(w http.ResponseWriter, r *http.Request) {
	topicID := r.PathValue("id")
	if !models.IsValidSafeID(topicID) {
		invalid(w)
		return
	}
	if _, err := s.opts.Store.GetTopic(r.Context(), topicID); err != nil {
		writeErr(w, http.StatusNotFound, errors.New("тему не знайдено"))
		return
	}
	lock, err := db.AcquireDaemonLock(db.StageLockPath(s.opts.LockPath, db.StageProduce))
	if err != nil {
		writeErr(w, http.StatusConflict, errors.New("триває виробництво, повторіть після завершення"))
		return
	}
	defer lock.Release()

	shots, err := s.opts.Store.ListTopicShots(r.Context(), topicID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	var pruned []db.TopicShot
	skipped := 0
	for _, sh := range shots {
		if sh.IsClean == nil || *sh.IsClean {
			continue
		}
		deleted, err := s.opts.Store.DeleteTopicShot(r.Context(), sh.ID)
		if errors.Is(err, db.ErrShotInUse) {
			skipped++
			continue
		}
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err)
			return
		}
		pruned = append(pruned, deleted)
	}
	if len(pruned) > 0 {
		if err := pipeline.PruneShotFiles(context.WithoutCancel(r.Context()), s.opts.Store, s.opts.Root, pruned); err != nil {
			s.feed.add("warn", "Брак прибрано, частину файлів залишено на диску")
		}
	}
	writeJSON(w, http.StatusOK, map[string]int{"deleted": len(pruned), "skipped": skipped})
}

func (s *Server) handleStocksKeySave(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Provider string `json:"provider"`
		Key      string `json:"key"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	envKey := map[string]string{
		"pexels":  "PEXELS_API_KEY",
		"pixabay": "PIXABAY_API_KEY",
	}[strings.ToLower(strings.TrimSpace(body.Provider))]
	if envKey == "" {
		writeErr(w, http.StatusBadRequest, errors.New("підтримуються лише Pexels та Pixabay"))
		return
	}
	val := strings.TrimSpace(body.Key)
	if len(val) < 6 || len(val) > 256 || strings.ContainsAny(val, "\r\n\t\x00\"'") {
		writeErr(w, http.StatusBadRequest, errors.New("перевірте формат API-ключа"))
		return
	}
	if strings.TrimSpace(s.opts.EnvPath) == "" {
		writeErr(w, http.StatusConflict, errors.New("шлях до .env не налаштовано"))
		return
	}
	if err := upsertEnvSecret(s.opts.EnvPath, envKey, val); err != nil {
		writeErr(w, http.StatusInternalServerError, errors.New("не вдалося зберегти ключ у .env"))
		return
	}
	cfg, _ := s.loadConfig()
	pexels := secretSet(cfg.LookupSecret("PEXELS_API_KEY"))
	pixabay := secretSet(cfg.LookupSecret("PIXABAY_API_KEY"))
	s.feed.add("info", "Збережено ключ стоків ("+strings.ToLower(body.Provider)+")")
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":     true,
		"stocks": map[string]bool{"pexels": pexels, "pixabay": pixabay},
	})
}

func upsertEnvSecret(envPath, key, val string) error {
	raw, err := os.ReadFile(envPath)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	sep := "\n"
	if strings.Contains(string(raw), "\r\n") {
		sep = "\r\n"
	}
	lines := []string{}
	if len(raw) > 0 {
		lines = strings.Split(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n")
		if len(lines) > 0 && lines[len(lines)-1] == "" {
			lines = lines[:len(lines)-1]
		}
	}
	replaced := false
	prefix := key + "="
	for i, line := range lines {
		if strings.HasPrefix(strings.TrimSpace(line), prefix) {
			lines[i] = prefix + val
			replaced = true
			break
		}
	}
	if !replaced {
		lines = append(lines, prefix+val)
	}
	out := strings.Join(lines, sep) + sep
	if err := os.MkdirAll(filepath.Dir(envPath), 0o755); err != nil {
		return err
	}
	tmp := envPath + ".tmp"
	if err := os.WriteFile(tmp, []byte(out), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, envPath)
}
