package chaos_toxiproxy_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"farms/internal/config"
	"farms/internal/db"
	"farms/internal/publisher"
	"farms/migrations"
	"farms/tests/chaos_toxiproxy"
)

const (
	metaToken   = "chaos-meta-credential"
	metaUser    = "17841400000000000"
	pullToken   = "chaos-pull-token-0123456789abcdef-x"
	trackerHost = "tracker.chaos.test"
	mediaHost   = "media.chaos.test"
	mediaBody   = "video"
	createPath  = "/v24.0/" + metaUser + "/media"
	submitPath  = "/v24.0/" + metaUser + "/media_publish"
	statusPath  = "/v24.0/9"
)

// platforms imitates the Meta Graph API and the tracker Worker on loopback and counts what it accepted.
type platforms struct {
	mu        sync.Mutex
	created   int
	published map[string]int // container -> accepted submits
	events    []db.TrackerEvent
	served    int
	pageSize  int
}

func (u *platforms) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	u.mu.Lock()
	defer u.mu.Unlock()
	reply := func(v any) { _ = json.NewEncoder(w).Encode(v) }
	// The production preflight reads the first byte without a platform credential.
	if r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/video.mp4") {
		if r.Header.Get("Authorization") != "" || r.Header.Get("Range") != "bytes=0-0" {
			http.Error(w, "unexpected media probe", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "video/mp4")
		http.ServeContent(w, r, "video.mp4", time.Time{}, strings.NewReader(mediaBody))
		return
	}
	want := metaToken
	if r.URL.Path == "/events" {
		want = pullToken
	}
	if r.Header.Get("Authorization") != "Bearer "+want {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/v24.0/"+metaUser && r.URL.Query().Get("fields") == "username":
		reply(map[string]string{"username": "chaos_local"})
	case r.Method == http.MethodPost && r.URL.Path == createPath:
		u.created++
		reply(map[string]string{"id": fmt.Sprintf("9%03d", u.created)})
	case r.Method == http.MethodPost && r.URL.Path == submitPath:
		id := r.FormValue("creation_id")
		u.published[id]++
		reply(map[string]string{"id": "777" + id})
	case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, statusPath):
		state := "FINISHED"
		if u.published[strings.TrimPrefix(r.URL.Path, "/v24.0/")] > 0 {
			state = "PUBLISHED"
		}
		reply(map[string]string{"status_code": state})
	case r.Method == http.MethodGet && r.URL.Path == "/events":
		u.served++
		after, _ := strconv.ParseInt(r.URL.Query().Get("after"), 10, 64)
		page := []db.TrackerEvent{}
		for _, e := range u.events {
			if e.Seq > after {
				page = append(page, e)
			}
		}
		more := len(page) > u.pageSize
		if more {
			page = page[:u.pageSize]
		}
		reply(map[string]any{"events": page, "more": more})
	default:
		http.Error(w, "unexpected "+r.Method+" "+r.URL.Path, http.StatusNotFound)
	}
}

// submits is the number of publications the platform accepted, over all containers.
func (u *platforms) submits() int {
	u.mu.Lock()
	defer u.mu.Unlock()
	n := 0
	for _, c := range u.published {
		n += c
	}
	return n
}

// detour sends the fixed public hosts of the real clients to the fault proxy and refuses any other
// host, so these tests cannot reach a real service.
type detour struct {
	to   *url.URL
	next http.RoundTripper
}

func (d detour) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Host != "graph.facebook.com" && r.URL.Host != trackerHost && r.URL.Host != mediaHost {
		return nil, errors.New("chaos: only loopback is allowed, got " + r.URL.Host)
	}
	out := r.Clone(r.Context())
	out.URL.Scheme, out.URL.Host, out.Host = d.to.Scheme, d.to.Host, d.to.Host
	return d.next.RoundTrip(out)
}

type world struct {
	t       *testing.T
	root    string
	store   *db.Store
	cfg     config.Config
	up      *platforms
	proxy   *chaos_toxiproxy.FaultProxy
	brand   db.Brand
	account db.PlatformAccount
	source  db.Source
	slots   int64
}

// newWorld wires the production Meta and tracker clients to the fault proxy through the default
// transport, which both of them use. Tests of this package must not run in parallel.
func newWorld(t *testing.T) *world {
	t.Helper()
	ctx, now := context.Background(), time.Now()
	w := &world{t: t, root: t.TempDir(), up: &platforms{published: map[string]int{}, pageSize: 2}}
	srv := httptest.NewServer(w.up)
	t.Cleanup(srv.Close)
	proxy, err := chaos_toxiproxy.NewFaultProxy(srv.URL)
	w.check(err)
	t.Cleanup(func() { _ = proxy.Close() })
	w.proxy = proxy
	to, err := url.Parse(proxy.URL())
	w.check(err)
	original := http.DefaultTransport
	next := original.(*http.Transport).Clone()
	next.Proxy = nil
	http.DefaultTransport = detour{to: to, next: next}
	t.Cleanup(func() { http.DefaultTransport = original; next.CloseIdleConnections() })

	w.cfg = config.Config{DiskMinFreeGB: 1, Extras: map[string]string{
		"META_ACCESS_TOKEN": metaToken, "IG_USER_ID": metaUser, "META_MEDIA_BASE_URL": "https://" + mediaHost,
		"TRACKER_ORIGIN": "https://" + trackerHost, "TRACKER_PULL_TOKEN": pullToken,
	}}
	for k, v := range w.cfg.Extras { // LookupSecret prefers a variable of the shell that runs the tests
		t.Setenv(k, v)
	}
	w.store, err = db.Open(filepath.Join(w.root, "data", "factory.db"))
	w.check(err)
	t.Cleanup(func() { _ = w.store.Close() })
	w.check(w.store.MigrateFS(ctx, migrations.FS))
	w.check(os.MkdirAll(filepath.Join(w.root, "temp"), 0o700))
	w.check(os.WriteFile(filepath.Join(w.root, "temp", "video.mp4"), []byte(mediaBody), 0o600))
	w.brand, err = w.store.CreateBrand(ctx, db.Brand{Slug: "chaos", Name: "Chaos", Niche: "tech", Language: "en-US", MarketCountry: "US", TargetTimezone: "UTC"}, now)
	w.check(err)
	w.account, err = w.store.CreateAccount(ctx, db.PlatformAccount{BrandID: w.brand.ID, Platform: "instagram", Handle: "@chaos_local",
		ExecutionMode: "official_api", AccountStatus: "ACTIVE", MaxPostsPerDay: 9, PostingWindowStart: "00:00", PostingWindowEnd: "23:59"}, now)
	w.check(err)
	w.check(w.store.ConfigurePublisher(ctx, w.account.ID, db.PublisherSettings{Mode: "official_api", Visibility: "public"}))
	w.source, _, err = w.store.AddOrGetSource(ctx, "https://youtu.be/chaos123456", now)
	w.check(err)
	return w
}

func (w *world) check(err error) {
	w.t.Helper()
	if err != nil {
		w.t.Fatal(err)
	}
}

func (w *world) exec(query string, args ...any) {
	w.t.Helper()
	_, err := w.store.Writer().Exec(query, args...)
	w.check(err)
}

// slot adds one finished video due for publication a minute ago.
func (w *world) slot() string {
	w.t.Helper()
	ctx, at := context.Background(), time.Now().Add(-time.Minute)
	w.slots++
	clip, _, err := w.store.CreateOrGetClip(ctx, db.SourceClip{SourceID: w.source.ID, StartMs: w.slots * 30000, EndMs: w.slots*30000 + 25000, RecipeID: "r"}, at)
	w.check(err)
	v, _, err := w.store.CreateOrGetVariant(ctx, db.Variant{ClipID: clip.ID, BrandID: w.brand.ID, RecipeID: "r", Language: "en-US"}, at)
	w.check(err)
	w.exec(`UPDATE variants SET status='READY', video_path='temp/video.mp4' WHERE id=?`, v.ID)
	p, _, err := w.store.CreateOrGetPublication(ctx, db.Publication{VariantID: v.ID, AccountID: w.account.ID, Platform: "instagram", ScheduledAt: db.FormatTime(at)}, at)
	w.check(err)
	return p.ID
}

// tick is one scheduler pass of the real publisher. Poll pauses are skipped, not waited for.
func (w *world) tick(ctx context.Context) (publisher.Report, error) {
	w.exec(`UPDATE publications SET next_retry_at=NULL WHERE next_retry_at IS NOT NULL`)
	return w.service().Run(ctx, publisher.Options{})
}

func (w *world) service() publisher.Service {
	return publisher.Service{Root: w.root, LockPath: filepath.Join(w.root, "data", "factory.lock"), Store: w.store, Config: w.cfg}
}

func (w *world) status(pubID string) (status string, commit int) {
	w.t.Helper()
	w.check(w.store.Reader().QueryRow(`SELECT status, commit_point_reached FROM publications WHERE id=?`, pubID).Scan(&status, &commit))
	return
}
