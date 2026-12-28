package server

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"farms/internal/backup"
	"farms/internal/config"
	"farms/internal/connect"
	"farms/internal/diskguard"
)

// copyResult puts the errors of a copy into the kinds of a connection.
func copyResult(err error, good string) connect.Result {
	kind := connect.Setting
	switch {
	case err == nil:
		return connect.Result{Kind: connect.OK, Detail: good}
	case errors.Is(err, backup.ErrPassword):
		kind = connect.BadKey
	case errors.Is(err, backup.ErrUnreachable), errors.Is(err, backup.ErrFolder), errors.Is(err, backup.ErrLocked):
		kind = connect.Network
	}
	return connect.Result{Kind: kind, Detail: upperFirst(err.Error())}
}

func upperFirst(text string) string {
	runes := []rune(text)
	if len(runes) == 0 {
		return text
	}
	return strings.ToUpper(string(runes[0])) + string(runes[1:])
}

// probeCopy looks at the place of the copies. It writes no copy: the journal and the card show the real ones.
func (s *Server) probeCopy(ctx context.Context, cfg config.Config, place string) connect.Result {
	switch place {
	case backup.ToFolder:
		dir := cfg.Value("BACKUP_COPY_DIR")
		if err := backup.CheckFolder(dir, s.opts.Root); err != nil {
			return copyResult(err, "")
		}
		good := "Папка доступна для запису"
		if backup.SameDrive(dir, s.opts.Root) {
			good += ". Вона на тому самому диску, що й програма: якщо диск зламається, зникнуть обидві копії"
		} else if free, err := diskguard.FreeBytes(dir); err == nil && free < 1<<30 {
			good += ", але вільного місця менше за 1 ГБ"
		}
		return connect.Result{Kind: connect.OK, Detail: good}
	case backup.ToRestic:
		r, err := backup.NewRestic(cfg, s.opts.Root)
		if err == nil {
			err = r.Check(ctx)
		}
		if err == nil && !backup.ResticOn(cfg) {
			return connect.Result{Kind: connect.OK, Detail: "Сховище відкривається. Копії туди надсилає ваша власна команда"}
		}
		return copyResult(err, "Сховище відкривається вашим паролем")
	}
	return connect.Result{Kind: connect.OK, Detail: "Команду збережено. Чи працює вона, покаже наступна копія"}
}

// sendCopies puts a new snapshot into every place and remembers on its card what became of it.
func (s *Server) sendCopies(ctx context.Context, cfg config.Config, file string) (done int, err error) {
	for _, o := range backup.Copies(ctx, cfg, s.opts.Root, file) {
		s.remember(ctx, o.Place, copyResult(o.Err, "Останню копію збережено"))
		if o.Err != nil {
			err = errors.Join(err, errors.New(connectionName(o.Place)+": "+o.Err.Error()))
			continue
		}
		done++
	}
	return done, err
}

// backupEvery is read before every check, so a new schedule needs no restart.
func (s *Server) backupEvery() time.Duration {
	cfg, err := s.loadConfig()
	if err != nil {
		return 24 * time.Hour
	}
	return cfg.BackupEvery()
}

func (s *Server) copiesRoutes() {
	s.mux.HandleFunc("POST /api/maintenance/copies/try", s.handleTrial)
	s.mux.HandleFunc("POST /api/maintenance/copies/restic", s.handleResticCreate)
	s.mux.HandleFunc("POST /api/maintenance/copies/password", s.handleResticPassword)
}

// handleTrial restores a copy into a separate folder and tells what is inside.
func (s *Server) handleTrial(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Place string `json:"place"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	cfg, err := s.loadConfig()
	if err != nil {
		writeErr(w, http.StatusConflict, err)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Minute)
	defer cancel()
	trial, err := backup.Try(ctx, cfg, s.opts.Root, body.Place)
	if err != nil {
		writeErr(w, http.StatusUnprocessableEntity, errors.New(copyResult(err, "").Detail))
		return
	}
	s.feed.add("info", "Пробне відновлення пройшло: "+connectionName(trial.Place))
	writeJSON(w, http.StatusOK, trial)
}

// handleResticCreate prepares a storage: a password file when there is none and the storage itself. It never touches a
// storage or a file that already exists.
func (s *Server) handleResticCreate(w http.ResponseWriter, r *http.Request) {
	var body saveRequest
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	protectSecrets(body.Values)
	s.connectMu.Lock()
	defer s.connectMu.Unlock()
	keys := integrationKeys[backup.ToRestic]
	now, next, changes, err := s.candidate(body, keys)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if next.Value("RESTIC_REPOSITORY") == "" {
		writeErr(w, http.StatusBadRequest, errors.New("спершу вкажіть, де буде сховище"))
		return
	}
	if backup.ResticPath(next, s.opts.Root) == "" {
		writeErr(w, http.StatusUnprocessableEntity, errors.New(upperFirst(backup.ErrNoRestic.Error())))
		return
	}
	if next.Value("RESTIC_PASSWORD_FILE") == "" {
		file, err := filepath.Abs(filepath.Join(s.opts.Root, "data", "restic", "password.txt"))
		if err == nil {
			err = backup.NewPassword(file)
		}
		if err != nil && !errors.Is(err, os.ErrExist) {
			writeErr(w, http.StatusConflict, errors.New("не вдалося створити файл із паролем"))
			return
		}
		changes["RESTIC_PASSWORD_FILE"] = file
		if next, err = now.With(changes); err != nil {
			writeErr(w, http.StatusConflict, err)
			return
		}
	}
	rs, err := backup.NewRestic(next, s.opts.Root)
	if err == nil {
		if err = rs.Check(r.Context()); err != nil && !errors.Is(err, backup.ErrPassword) && !errors.Is(err, backup.ErrLocked) {
			if made := rs.Init(r.Context()); made == nil {
				err = rs.Check(r.Context())
			}
		}
	}
	if err != nil {
		writeErr(w, http.StatusUnprocessableEntity, errors.New(copyResult(err, "").Detail))
		return
	}
	if err := config.Save(s.opts.EnvPath, changes); err != nil {
		writeErr(w, http.StatusConflict, err)
		return
	}
	s.remember(r.Context(), backup.ToRestic, copyResult(nil, "Сховище готове. Перша копія вирушить туди після наступного бекапу"))
	s.feed.add("info", "Сховище restic готове")
	s.writeConnection(w, r, backup.ToRestic, keys)
}

// handleResticPassword shows the file in Explorer. The password itself is never sent to the window.
func (s *Server) handleResticPassword(w http.ResponseWriter, _ *http.Request) {
	cfg, err := s.loadConfig()
	file := cfg.Value("RESTIC_PASSWORD_FILE")
	if err != nil || file == "" {
		writeErr(w, http.StatusConflict, errors.New("файла з паролем ще немає"))
		return
	}
	if st, err := os.Stat(file); err != nil || st.IsDir() {
		writeErr(w, http.StatusConflict, errors.New(upperFirst(backup.ErrNoPassword.Error())))
		return
	}
	s.desk.reveal(file)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}
