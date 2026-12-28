package update

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"farms/internal/components"
	"farms/internal/db"
	"farms/internal/diskguard"
)

// FeedPath names the address updates are published at. It travels with every version.
const FeedPath = "config/updates.json"

// Steps of the preparation. The farm goes on working during all of them.
const (
	StepCheck    = "check"
	StepDownload = "download"
	StepUnpack   = "unpack"
	StepTrial    = "trial"
)

var errOffline = errors.New("немає зв’язку з адресою оновлень. Спробуйте пізніше або виберіть файл оновлення")

// Status is what the preparation does right now or why the last one stopped.
type Status struct {
	Step    string    `json:"step"`
	Done    int64     `json:"done"`
	Total   int64     `json:"total"`
	Error   string    `json:"error,omitempty"`
	Checked time.Time `json:"checked_at,omitzero"`
}

// Manager prepares updates of one farm inside of the working core.
type Manager struct {
	Root     string
	Program  string // the folder of the installed program, "" in a checkout
	Shell    string // the window that opens after the switch, "" when there is only the core
	Store    *db.Store
	Patience time.Duration
	Free     func(string) (uint64, error)
	Pause    func(attempt int) time.Duration // between two tries of a broken download, nil is the usual one
	Self     string                          // the working core, copied to carry out the switch

	mu     sync.Mutex
	st     Status
	offer  *Release
	base   string
	cancel context.CancelFunc
	ended  chan struct{} // closed when the present preparation has stopped
}

// NewManager reads what the last run has found and prepared.
func NewManager(root, program string, store *db.Store) *Manager {
	self, _ := os.Executable()
	m := &Manager{Root: root, Program: program, Store: store, Patience: 3 * time.Minute, Free: diskguard.FreeBytes, Self: self}
	if program != "" {
		m.Shell = filepath.Join(program, ShellExe)
	}
	m.base, _ = feed(root)
	if st, err := os.Stat(at(root, "checked")); err == nil {
		m.st.Checked = st.ModTime().UTC()
	}
	raw, err := os.ReadFile(at(root, "offer", ReleaseName))
	sig, errSig := os.ReadFile(at(root, "offer", SignatureName))
	if err == nil && errSig == nil {
		if r, err := Open(raw, sig); err == nil && m.fits(context.Background(), r) == nil && m.reachable(r) {
			m.offer = &r
		}
	}
	return m
}

// reachable is false for an update chosen as a file whose kit has been used up: there is nowhere to load it from.
func (m *Manager) reachable(r Release) bool {
	file := r.kitFile(m.base)
	return m.base != "" || components.NewFetcher(at(m.Root, "downloads"), nil).Have(file) == file.Size
}

// feed reads the address: https, or this computer for a trial of the whole route.
func feed(root string) (string, error) {
	var f struct {
		Feed string `json:"feed"`
	}
	if err := readJSON(filepath.Join(root, filepath.FromSlash(FeedPath)), &f); err != nil || f.Feed == "" {
		return "", err
	}
	u, err := url.Parse(f.Feed)
	if err != nil || u.User != nil || u.RawQuery != "" || u.Host == "" || u.Scheme != "https" && (u.Scheme != "http" || u.Hostname() != "127.0.0.1") {
		return "", errors.New("адреса оновлень некоректна")
	}
	return strings.TrimSuffix(u.String(), "/") + "/", nil
}

// Online reports whether this version knows where updates are published.
func (m *Manager) Online() bool { return m.base != "" }

// Installed is the version of the program on this computer.
func (m *Manager) Installed() string {
	p, _ := components.InstalledPack(m.Root)
	return p.Version
}

func (m *Manager) fits(ctx context.Context, r Release) error {
	latest, err := m.Store.LatestMigration(ctx)
	if err != nil {
		return err
	}
	return r.Fits(m.Installed(), latest)
}

// Status returns the progress and the version on offer, nil when there is none.
func (m *Manager) Status() (Status, *Release) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.st, m.offer
}

// Prepared returns the switch that only waits for the farm to pause.
func (m *Manager) Prepared() (Journal, bool) {
	j := ReadJournal(m.Root)
	return j, j.Phase == Ready && j.From == m.Installed()
}

// Cost is what an update asks of this computer before the first byte is loaded.
type Cost struct {
	Download int64  `json:"download"`
	Need     int64  `json:"need"`
	Free     int64  `json:"free"`
	Fits     bool   `json:"fits"`
	Parts    []Part `json:"parts"`
}

// Price adds the kit, the parts that come anew, the copy of the old program and three copies of the database.
func (m *Manager) Price(r Release) (Cost, error) {
	c := Cost{Parts: r.changed(m.Root)}
	left := r.Kit.Size - components.NewFetcher(at(m.Root, "downloads"), nil).Have(r.kitFile(""))
	c.Download, c.Need = left, left+3*r.Kit.Unpacked
	for _, p := range c.Parts {
		c.Download += p.Download
		c.Need += p.Download + p.Unpacked
	}
	if st, err := os.Stat(filepath.Join(m.Root, "data", "factory.db")); err == nil {
		c.Need += 3 * st.Size()
	}
	free, err := m.Free(m.Root)
	if err == nil && m.Program != "" {
		var other uint64
		if other, err = m.Free(m.Program); err == nil {
			free = min(free, other)
		}
	}
	if err != nil {
		return c, fmt.Errorf("не вдалося дізнатися вільне місце: %w", err)
	}
	c.Free = int64(min(free, 1<<62))
	c.Fits = c.Free >= c.Need+components.Spare
	return c, nil
}

func (m *Manager) room(r Release) error {
	c, err := m.Price(r)
	if err == nil && !c.Fits {
		err = fmt.Errorf("%w: потрібно %.1f ГБ, вільно %.1f ГБ. Звільніть місце й повторіть", components.ErrNoSpace,
			float64(c.Need+components.Spare)/(1<<30), float64(c.Free)/(1<<30))
	}
	return err
}

// start runs one preparation at a time. The reason of a failure stays for the window.
func (m *Manager) start(step string, work func(ctx context.Context) error) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.st.Step != "" {
		return ErrBusy
	}
	if InProgress(m.Root) {
		return ErrBusy
	}
	ctx, cancel := context.WithCancel(context.Background())
	m.cancel = cancel
	m.st = Status{Step: step, Checked: m.st.Checked}
	ended := make(chan struct{})
	m.ended = ended
	go func() {
		defer close(ended)
		defer cancel()
		err := work(ctx)
		m.mu.Lock()
		defer m.mu.Unlock()
		m.st.Step, m.st.Error = "", ""
		if err != nil && ctx.Err() == nil {
			m.st.Error = err.Error()
		}
	}()
	return nil
}

func (m *Manager) step(name string, total int64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.st.Step, m.st.Done, m.st.Total = name, 0, total
}

func (m *Manager) progress(done int64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.st.Done = done
}

// Cancel stops the preparation, what has been loaded stays. Wait returns when it has stopped.
func (m *Manager) Cancel() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.cancel != nil {
		m.cancel()
	}
}

// Wait returns when nothing is being prepared.
func (m *Manager) Wait() {
	m.mu.Lock()
	ended := m.ended
	m.mu.Unlock()
	if ended != nil {
		<-ended
	}
}

// Look is the daily check. Nobody has asked for it, so a dead line is not a failure worth a message.
func (m *Manager) Look(every time.Duration) {
	if st, _ := m.Status(); m.Program == "" || !m.Online() || st.Step != "" || time.Since(st.Checked) < every {
		return
	}
	if m.Check() == nil {
		m.Wait()
		m.mu.Lock()
		m.st.Error = ""
		m.mu.Unlock()
	}
}

// Check asks the published address for a newer version.
func (m *Manager) Check() error {
	if m.base == "" {
		return errors.New("адресу оновлень для цієї збірки не задано. Виберіть файл оновлення")
	}
	return m.start(StepCheck, func(ctx context.Context) error {
		ctx, cancel := context.WithTimeout(ctx, 40*time.Second)
		defer cancel()
		raw, err := m.read(ctx, ReleaseName)
		if err != nil {
			return err
		}
		sig, err := m.read(ctx, SignatureName)
		if err != nil {
			return err
		}
		r, err := Open(raw, sig)
		if err != nil {
			return err
		}
		m.mu.Lock()
		m.st.Checked = time.Now().UTC()
		m.mu.Unlock()
		if err := components.WriteAtomic(at(m.Root, "checked"), nil); err != nil { // its time is the time of the check
			return err
		}
		if err := m.fits(ctx, r); errors.Is(err, ErrNewest) {
			m.forget()
			return nil
		} else if err != nil {
			return err
		}
		return m.keep(r, raw, sig)
	})
}

func (m *Manager) read(ctx context.Context, name string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, m.base+name, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "setup")
	client := &http.Client{CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 10 || via[0].URL.Scheme == "https" && req.URL.Scheme != "https" {
			return errOffline
		}
		return nil
	}}
	resp, err := client.Do(req)
	if err != nil {
		return nil, errOffline
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%w (відповідь %d)", errOffline, resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, errOffline
	}
	return raw, nil
}

func (m *Manager) keep(r Release, raw, sig []byte) error {
	if err := errors.Join(components.WriteAtomic(at(m.Root, "offer", ReleaseName), raw), components.WriteAtomic(at(m.Root, "offer", SignatureName), sig)); err != nil {
		return err
	}
	m.mu.Lock()
	m.offer = &r
	m.mu.Unlock()
	return nil
}

func (m *Manager) forget() {
	_ = os.RemoveAll(at(m.Root, "offer"))
	m.mu.Lock()
	m.offer = nil
	m.mu.Unlock()
}

// Notes reads what a version has changed for its buyer from desktop/changes.json, for cmd/release.
func Notes(file, version string) ([]string, error) {
	var all map[string][]string
	raw, err := os.ReadFile(file)
	if err == nil {
		err = json.Unmarshal(raw, &all)
	}
	if err != nil {
		return nil, err
	}
	if len(all[version]) == 0 {
		return nil, fmt.Errorf("%s: опишіть зміни версії %s словами для покупця", filepath.Base(file), version)
	}
	return all[version], nil
}
