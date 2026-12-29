// Package server hosts the embedded loopback Workbench, streams live events and shares the scheduler with the headless daemon.
package server

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"farms/internal/cloudart"
	"farms/internal/commons"
	"farms/internal/config"
	"farms/internal/connect"
	"farms/internal/db"
	"farms/internal/devices"
	"farms/internal/digest"
	"farms/internal/events"
	"farms/internal/scheduler"
	"farms/internal/telegram"
	"farms/internal/update"
)

//go:embed web
var webFS embed.FS

// Options configures the Workbench server.
type Options struct {
	Owner    *db.DaemonLock // Borrowed from the CLI until Serve returns.
	Root     string         // project root (made absolute by New)
	EnvPath  string
	Store    *db.Store
	LockPath string
	Logger   *slog.Logger
	Version  string
	Instance string // Non-secret identifier for reopening the same local UI.
	Program  string // folder of the installed program, "" in a checkout
	// ShutdownToken enables POST /api/system/shutdown for the desktop launcher; empty disables it.
	ShutdownToken string
}

// Server is the Workbench HTTP handler with in-process pipeline run state.
type Server struct {
	loop    *scheduler.Loop
	bot     *telegram.Bot
	opts    Options
	mux     *http.ServeMux
	feed    *feed
	run     *runState
	devExec devices.ExecuteFunc
	desk    desktop // windows of the system: a test puts its own in place
	gateway liveGateway
	storage storageCache
	mix     mixCache
	dupes   dupesJob
	free    *commons.Client
	cloud   *cloudart.Engine // drawings from a cloud model, works in the background
	setup   *setupState      // nil in a checkout
	updates *update.Manager
	quiet   quiet
	held    atomic.Bool // a version that still proves itself does no work
	pc      pcFacts
	support supportState
	first   sync.Mutex // one change of the first-run wizard at a time
	freeMu  sync.Mutex
	frameMu sync.Mutex // one preview frame is drawn at a time

	digest      digest.Loop
	watchdog    watchdogState
	autopilotMu sync.Mutex
	connectMu   sync.Mutex // one change of the connections at a time
	telegramMu  sync.Mutex // one message of the window at a time
	prober      connect.Prober
	sums        sumCache
	searches    searches

	stopMu sync.Mutex
	stop   context.CancelFunc // cancels the running Serve; set while it accepts requests
}

// New builds the Workbench handler. The pipeline itself still runs through pipeline.RunPass under
// data/factory.lock, so CLI `factory run` and the UI can never process jobs at the same time.
func New(opts Options) (*Server, error) {
	if opts.Store == nil {
		return nil, errors.New("server: Store обов'язковий")
	}
	if abs, err := filepath.Abs(opts.Root); err == nil {
		opts.Root = abs
	}
	if opts.Logger == nil {
		opts.Logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	s := &Server{opts: opts, mux: http.NewServeMux(), feed: newFeed(300), run: &runState{}, free: commons.New(), prober: connect.New()}
	if err := s.routes(); err != nil {
		return nil, err
	}
	s.cloud = s.cloudEngine()
	s.openSetup()
	s.updates = update.NewManager(opts.Root, opts.Program, opts.Store)
	s.held.Store(update.Held(opts.Root))
	s.prepareLoop()
	return s, nil
}

func (s *Server) routes() error {
	static, err := fs.Sub(webFS, "web")
	if err != nil {
		return err
	}
	s.mux.Handle("GET /", staticHandler(static))

	s.mux.HandleFunc("GET /api/info", s.handleInfo)
	s.healthRoutes()
	s.mux.HandleFunc("GET /api/doctor", s.handleDoctor)
	s.integrationRoutes()
	s.mux.HandleFunc("POST /api/llm/test", s.handleLLMTest)

	s.mux.HandleFunc("GET /api/brands", s.handleBrands)
	s.mux.HandleFunc("POST /api/brands", s.handleBrandCreate)
	s.mux.HandleFunc("POST /api/brands/{id}/status", s.handleBrandStatus)
	s.mux.HandleFunc("POST /api/accounts/{id}/publisher", s.handlePublisher)
	s.mux.HandleFunc("POST /api/accounts/{id}/login", s.handleBrowser)
	s.mux.HandleFunc("POST /api/publications/{id}/publish", s.handleBrowser)
	s.mux.HandleFunc("GET /media/publisher/{id}", s.handleScreenshot)
	s.mux.HandleFunc("GET /api/accounts", s.handleAccounts)
	s.mux.HandleFunc("POST /api/accounts", s.handleAccountCreate)
	s.mux.HandleFunc("POST /api/accounts/{id}/action", s.handleAccountAction)
	s.mux.HandleFunc("PUT /api/accounts/{id}/limits", s.handleAccountLimits)

	s.mux.HandleFunc("GET /api/sources", s.handleSources)
	s.sourceRoutes()
	s.mux.HandleFunc("POST /api/sources", s.handleSourceAdd)
	s.mux.HandleFunc("GET /api/clips", s.handleClips)
	s.mux.HandleFunc("GET /api/variants", s.handleVariants)
	s.mux.HandleFunc("GET /api/run", s.handleRunState)
	s.mux.HandleFunc("GET /api/run/preview", s.handleRunPreview)
	s.mux.HandleFunc("POST /api/run", s.handleRunStart)
	s.mux.HandleFunc("POST /api/run/stop", s.handleRunStop)
	s.mux.HandleFunc("POST /api/retry", s.handleRetry)
	s.mux.HandleFunc("POST /api/retry-now", s.handleRetryNow)
	s.mux.HandleFunc("GET /api/events/stream", s.handleEventStream)

	s.mux.HandleFunc("GET /api/publications", s.handlePublications)
	s.mux.HandleFunc("POST /api/variants/{id}/approve", s.handleApprove)
	s.mux.HandleFunc("POST /api/publications/{id}/confirm", s.handleConfirm)
	s.mux.HandleFunc("POST /api/publications/{id}/resolve", s.handleResolve)
	s.mux.HandleFunc("POST /api/publications/{id}/open-folder", s.handleOpenFolder)
	s.mux.HandleFunc("GET /media/variant/{id}/{kind}", s.handleMedia)
	s.workbenchRoutes()
	s.economyRoutes()
	s.topicRoutes()
	s.policyRoutes()
	s.maintenanceRoutes()
	s.deviceRoutes()
	s.onboardingRoutes()
	s.feedRoutes()
	s.f2Routes()
	s.replicationRoutes()
	s.studioRoutes()
	s.allocatorRoutes()
	s.missionRoutes()
	s.passportRoutes()
	s.uiExtrasRoutes()
	s.scriptRoutes()
	s.setupRoutes()
	s.firstRunRoutes()
	s.readinessRoutes()
	s.videoReviewRoutes()
	s.calendarMoveRoutes()
	s.scheduleRoutes()
	s.coverRoutes()
	s.revisionRoutes()
	s.supportRoutes()
	s.cloudArtRoutes()
	s.updateRoutes()
	return nil
}

// staticTypes pins MIME types: the Windows registry may map .js to text/plain, which browsers
// refuse to execute under X-Content-Type-Options: nosniff.
var staticTypes = map[string]string{
	".html": "text/html; charset=utf-8",
	".js":   "text/javascript; charset=utf-8",
	".css":  "text/css; charset=utf-8",
	".svg":  "image/svg+xml",
	".ico":  "image/x-icon",
	".ttf":  "font/ttf",
	".txt":  "text/plain; charset=utf-8",
}

func staticHandler(fsys fs.FS) http.Handler {
	files := http.FileServerFS(fsys)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ext := strings.ToLower(path.Ext(r.URL.Path))
		if strings.HasSuffix(r.URL.Path, "/") {
			ext = ".html"
		}
		if ct, ok := staticTypes[ext]; ok {
			w.Header().Set("Content-Type", ct)
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Security-Policy",
			"default-src 'self'; img-src 'self' data:; media-src 'self' blob:; style-src 'self'; script-src 'self'; connect-src 'self' ipc: http://ipc.localhost https://ipc.localhost; frame-ancestors 'none'")
		files.ServeHTTP(w, r)
	})
}

// Handler returns the guarded HTTP handler.
func (s *Server) Handler() http.Handler {
	return s.guard(s.mux)
}

// Serve accepts an already reserved local port. CLI startup checks for an existing
// instance before opening the database or acquiring any background locks.
func (s *Server) Serve(ctx context.Context, ln net.Listener, onReady func(url string)) error {
	if err := ValidateLoopbackAddr(ln.Addr().String()); err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	s.setStop(cancel)
	defer s.setStop(nil)
	srv := &http.Server{
		Handler:           s.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		BaseContext:       func(net.Listener) context.Context { return ctx },
	}
	url := "http://" + ln.Addr().String() + "/"
	s.digest.Weekly = s.weeklyTick(url + "?weekly=1#analytics")
	if s.opts.Owner == nil {
		owner, err := LockScheduler(s.opts.Root)
		if err != nil {
			return err
		}
		defer owner.Release()
	}
	s.feed.add("info", "Workbench запущено: "+url)
	stop := s.startProven(ctx)
	defer func() {
		cancel()
		s.run.shutdown()
		s.closeUpdates()
		stop()
		s.closeSetup()
		s.run.wait()
	}()
	errCh := make(chan error, 1)
	go func() { errCh <- srv.Serve(ln) }()
	if onReady != nil {
		onReady(url)
	}
	select {
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := srv.Shutdown(shutdownCtx); err != nil {
			_ = srv.Close()
		}
		return nil
	case err := <-errCh:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	}
}

// ValidateLoopbackAddr refuses to expose the Workbench beyond this machine: it has no auth and can
// start pipeline runs, so HTTP_ADDR must bind 127.0.0.1, ::1 or localhost.
func ValidateLoopbackAddr(addr string) error {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("некоректний HTTP_ADDR %q: %w", addr, err)
	}
	if !isLoopbackHost(host) {
		return fmt.Errorf("HTTP_ADDR %q має слухати лише loopback (127.0.0.1/localhost): UI не має авторизації", addr)
	}
	return nil
}

func isLoopbackHost(host string) bool {
	host = strings.Trim(strings.ToLower(host), "[]")
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// guard blocks DNS-rebinding (non-loopback Host header) and cross-site requests: every mutating
// request must carry X-Factory-UI (a simple HTML form or foreign page cannot set it without a
// CORS preflight, which this server never approves) and a same-origin Origin when present.
func (s *Server) guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := r.Host
		if h, _, err := net.SplitHostPort(r.Host); err == nil {
			host = h
		}
		if !isLoopbackHost(host) {
			http.Error(w, "forbidden host", http.StatusForbidden)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			if r.Header.Get("X-Factory-UI") != "1" {
				http.Error(w, "missing X-Factory-UI header", http.StatusForbidden)
				return
			}
			if origin := r.Header.Get("Origin"); origin != "" && origin != "http://"+r.Host {
				http.Error(w, "cross-origin request rejected", http.StatusForbidden)
				return
			}
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")
		if s.heldBack(w, r) {
			return
		}
		if strings.HasPrefix(r.URL.Path, "/api/") && r.URL.Path != "/api/events/stream" {
			w = s.jsonGuard(w)
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) loadConfig() (config.Config, error) {
	cfg, err := config.Load(s.opts.EnvPath)
	events.Protect(cfg.SecretValues()...)
	return cfg, err
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if g, ok := w.(*guardedJSON); ok {
		v = g.clean(v)
	}
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]string{"error": err.Error()})
}

func decodeJSON(r *http.Request, v any) error {
	dec := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 1<<20))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return errors.New("некоректний JSON")
	}
	if dec.Decode(new(any)) != io.EOF {
		return errors.New("очікується один JSON-об’єкт")
	}
	return nil
}
