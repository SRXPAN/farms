package server

import (
	"context"
	"farms/internal/db"
	"farms/internal/pipeline"
	"farms/internal/publisher"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

func (s *Server) handlePublisher(w http.ResponseWriter, r *http.Request) {
	var body db.PublisherSettings
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, 400, err)
		return
	}
	if s.notHere(w, strings.TrimSpace(body.Mode)) {
		return
	}
	lock, err := db.AcquireDaemonLock(s.opts.LockPath)
	if err != nil {
		writeErr(w, 409, err)
		return
	}
	defer lock.Release()
	if err = s.opts.Store.ConfigurePublisher(r.Context(), r.PathValue("id"), body); err != nil {
		writeErr(w, 400, err)
		return
	}
	writeJSON(w, 200, body)
}

func (s *Server) browserJob(login string, o publisher.Options) (runSnapshot, error) {
	kind := "Camoufox · publish"
	if login != "" {
		kind = "Camoufox · login " + login
	}
	return s.startJob(kind, o.DryRun, func(ctx context.Context) (*pipeline.RunSummary, string, error) {
		c, err := s.loadConfig()
		if err != nil {
			return nil, "", err
		}
		svc := publisher.Service{Root: s.opts.Root, LockPath: s.opts.LockPath, Config: c, Store: s.opts.Store, Bot: s.bot,
			Refresh: pipeline.EvidenceRefresh(pipeline.PassOptions{Root: s.opts.Root, Config: c, Store: s.opts.Store})}
		if login != "" {
			if err := svc.Login(ctx, login); err != nil {
				return nil, "", err
			}
			return nil, "ACTIVE", nil
		}
		report, err := svc.Run(ctx, o)
		return nil, report.String(), err
	})
}

func (s *Server) handleBrowser(w http.ResponseWriter, r *http.Request) {
	if s.notHere(w, "camoufox") {
		return
	}
	id := r.PathValue("id")
	login := id
	var opts publisher.Options
	if strings.HasSuffix(r.URL.Path, "/publish") {
		var body struct {
			Visibility string `json:"visibility"`
		}
		if err := decodeJSON(r, &body); err != nil {
			writeErr(w, 400, err)
			return
		}
		login = ""
		opts.Publication = id
		opts.Visibility = body.Visibility
	}
	snap, err := s.browserJob(login, opts)
	if err != nil {
		writeErr(w, 409, err)
		return
	}
	writeJSON(w, 202, snap)
}

func (s *Server) handleScreenshot(w http.ResponseWriter, r *http.Request) {
	a, err := s.opts.Store.PublisherAccount(r.Context(), r.PathValue("id"))
	if err != nil || a.Screenshot == "" {
		http.NotFound(w, r)
		return
	}
	pubDir, err1 := filepath.Abs(filepath.Join(s.opts.Root, "logs", "publisher"))
	devDir, err2 := filepath.Abs(filepath.Join(s.opts.Root, "logs", "devices"))
	path, e := filepath.EvalSymlinks(a.Screenshot)
	parent := filepath.Dir(path)
	allowed := (err1 == nil && strings.EqualFold(parent, pubDir)) || (err2 == nil && strings.EqualFold(parent, devDir))
	if e != nil || !allowed || !strings.EqualFold(filepath.Ext(path), ".png") {
		http.NotFound(w, r)
		return
	}
	st, e := os.Stat(path)
	if e != nil || !st.Mode().IsRegular() {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "image/png")
	http.ServeFile(w, r, path)
}
