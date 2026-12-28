package components

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"farms/internal/db"
	"farms/internal/diskguard"
	"farms/internal/toolchain"
)

// Phases of one component during an installation.
const (
	PhaseWait     = "wait"
	PhaseDownload = "download"
	PhaseUnpack   = "unpack"
	PhaseCheck    = "check"
	PhaseReady    = "ready"
	PhaseFailed   = "failed"
)

// spare stays free after an installation, so that the database of the farm can always be written.
const spare = 1 << 30

// ErrBusy means another installation runs.
var ErrBusy = errors.New("встановлення вже триває")

// Item is the state of one component for a person.
type Item struct {
	ID        string    `json:"id"`
	Condition Condition `json:"condition"`
	Detail    string    `json:"detail,omitempty"`
	Kept      int64     `json:"kept"` // bytes of an unfinished download on the disk
}

// Job is the progress of the last installation.
type Job struct {
	Running  bool              `json:"running"`
	Started  time.Time         `json:"started_at,omitzero"`
	Finished time.Time         `json:"finished_at,omitzero"`
	Done     int64             `json:"done"`
	Total    int64             `json:"total"`
	Phases   map[string]string `json:"phases"`
	Order    []string          `json:"order"`
	Error    string            `json:"error,omitempty"`
	ErrorID  string            `json:"error_id,omitempty"`
	Detail   string            `json:"-"` // the answer of the network, for the journal only
	Canceled bool              `json:"canceled,omitempty"`
}

// Manager owns the components of one farm.
type Manager struct {
	root    string
	catalog Catalog
	loader  *downloader
	free    func(string) (uint64, error)
	after   func() // the core looks for its programs again

	mu     sync.Mutex
	items  map[string]Item
	job    Job
	cancel context.CancelFunc
	wg     sync.WaitGroup
}

// Open reads the signed list of root and ends a replacement that was interrupted.
func Open(root string) (*Manager, error) {
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	catalog, err := Load(abs)
	if err != nil {
		return nil, err
	}
	return newManager(abs, catalog), nil
}

func newManager(root string, catalog Catalog) *Manager {
	m := &Manager{root: root, catalog: catalog, free: diskguard.FreeBytes, items: map[string]Item{}}
	m.loader = newDownloader(m.downloads())
	m.after = func() { _ = toolchain.Resolve(root).ActivateProcess() }
	if lock, err := m.lock(); err == nil { // another process may be installing right now
		m.recoverSwaps()
		_ = lock.Release()
	}
	m.Refresh(false)
	return m
}

// lock keeps the window and the command line from installing into one farm at the same time.
func (m *Manager) lock() (*db.DaemonLock, error) {
	name := filepath.Join(m.root, filepath.FromSlash(stateDir), "install.lock")
	if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
		return nil, diskError(err)
	}
	lock, err := db.AcquireDaemonLock(name)
	if errors.Is(err, db.ErrDaemonAlreadyRunning) {
		return nil, ErrBusy
	}
	return lock, err
}

// Catalog returns the list this manager installs from.
func (m *Manager) Catalog() Catalog { return m.catalog }

// Refresh looks at the disk again. deep compares every byte and takes a while.
func (m *Manager) Refresh(deep bool) {
	for _, c := range m.catalog.Components {
		m.look(c, deep)
	}
}

func (m *Manager) look(c Component, deep bool) Item {
	item := Item{ID: c.ID}
	item.Condition, item.Detail = m.Inspect(c, deep)
	if item.Condition != Ready {
		for _, f := range c.Files {
			item.Kept += m.loader.have(f)
		}
	}
	m.mu.Lock()
	m.items[c.ID] = item
	m.mu.Unlock()
	return item
}

// Verify compares every byte of one component with the list.
func (m *Manager) Verify(id string) (Item, error) {
	c, ok := m.catalog.Find(id)
	if !ok {
		return Item{}, errors.New("невідомий компонент")
	}
	return m.look(c, true), nil
}

// Items returns the last known state in the order of the list.
func (m *Manager) Items() []Item {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]Item, 0, len(m.items))
	for _, c := range m.catalog.Components {
		out = append(out, m.items[c.ID])
	}
	return out
}

// Complete is true when the farm can make a video: every required part and at least one voice.
func (m *Manager) Complete() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	voice := false
	for _, c := range m.catalog.Components {
		ready := m.items[c.ID].Condition == Ready
		if c.Required && !ready {
			return false
		}
		voice = voice || c.Language != "" && ready
	}
	return voice
}

// Status is a copy of the progress.
func (m *Manager) Status() Job {
	m.mu.Lock()
	defer m.mu.Unlock()
	job := m.job
	job.Phases = map[string]string{}
	for k, v := range m.job.Phases {
		job.Phases[k] = v
	}
	job.Order = slices.Clone(m.job.Order)
	return job
}

// Plan is what a choice costs before the first byte is downloaded.
type Plan struct {
	Order    []string `json:"order"`
	Download int64    `json:"download"` // still to be fetched
	Need     int64    `json:"need"`     // free space the installation asks for
	Free     int64    `json:"free"`
	Fits     bool     `json:"fits"`
}

// PlanFor adds the parts the choice depends on and leaves out those that are ready, unless repair is asked.
func (m *Manager) PlanFor(ids []string, repair bool) (Plan, error) {
	if len(ids) == 0 {
		return Plan{}, errors.New("виберіть, що встановити")
	}
	want := map[string]bool{}
	var add func(id string, asked bool) error
	add = func(id string, asked bool) error {
		c, ok := m.catalog.Find(id)
		if !ok {
			return errors.New("невідомий компонент")
		}
		for _, need := range c.Needs {
			if err := add(need, false); err != nil {
				return err
			}
		}
		m.mu.Lock()
		ready := m.items[id].Condition == Ready
		m.mu.Unlock()
		if !ready || asked && repair {
			want[id] = true
		}
		return nil
	}
	for _, id := range ids {
		if err := add(id, true); err != nil {
			return Plan{}, err
		}
	}
	p := Plan{Order: []string{}}
	counted := map[string]bool{}
	for _, c := range m.catalog.Components {
		if !want[c.ID] {
			continue
		}
		p.Order = append(p.Order, c.ID)
		p.Need += c.UnpackedBytes
		for _, f := range c.Files {
			if !counted[f.SHA256] { // two adapters share a package, it is fetched once
				counted[f.SHA256] = true
				p.Download += f.Size - m.loader.have(f)
			}
		}
	}
	p.Need += p.Download
	free, err := m.free(m.root)
	if err != nil {
		return p, fmt.Errorf("не вдалося дізнатися вільне місце: %w", err)
	}
	p.Free = int64(min(free, 1<<62))
	p.Fits = p.Free >= p.Need+spare
	return p, nil
}

// Start installs the choice in the background. The terms of every part have been shown and accepted by the caller.
func (m *Manager) Start(ids []string, repair bool) error {
	plan, err := m.PlanFor(ids, repair)
	if err != nil {
		return err
	}
	if len(plan.Order) == 0 {
		return errors.New("усе вибране вже встановлено")
	}
	if !plan.Fits {
		return fmt.Errorf("%w: потрібно %.1f ГБ, вільно %.1f ГБ. Звільніть місце й повторіть", ErrNoSpace, float64(plan.Need+spare)/(1<<30), float64(plan.Free)/(1<<30))
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.job.Running {
		return ErrBusy
	}
	lock, err := m.lock()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(context.Background())
	m.cancel = cancel
	m.job = Job{Running: true, Started: time.Now().UTC(), Phases: map[string]string{}, Order: plan.Order}
	for _, id := range plan.Order {
		c, _ := m.catalog.Find(id)
		m.job.Phases[id] = PhaseWait
		m.job.Total += c.DownloadBytes()
	}
	m.wg.Add(1)
	go func() {
		defer m.wg.Done()
		defer cancel()
		defer func() { _ = lock.Release() }()
		m.work(ctx, plan.Order)
	}()
	return nil
}

func (m *Manager) work(ctx context.Context, order []string) {
	var before int64
	for _, id := range order {
		c, _ := m.catalog.Find(id)
		m.phase(id, PhaseDownload)
		err := m.install(ctx, c, func(done int64) {
			m.mu.Lock()
			m.job.Done = before + done
			m.mu.Unlock()
		})
		m.look(c, false)
		if err != nil {
			m.mu.Lock()
			m.job.Phases[id] = PhaseFailed
			if m.job.Canceled = ctx.Err() != nil; !m.job.Canceled {
				m.job.Error, m.job.ErrorID, m.job.Detail = err.Error(), id, err.Error()
				if errors.Is(err, ErrOffline) {
					m.job.Error = ErrOffline.Error()
				}
			}
			m.finish()
			m.mu.Unlock()
			return
		}
		before += c.DownloadBytes()
		m.phase(id, PhaseReady)
		m.after()
	}
	_ = os.RemoveAll(m.downloads()) // everything is in place, the archives only take space
	m.mu.Lock()
	m.finish()
	m.mu.Unlock()
}

func (m *Manager) finish() {
	m.job.Running, m.job.Finished = false, time.Now().UTC()
}

func (m *Manager) phase(id, phase string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.job.Phases != nil {
		m.job.Phases[id] = phase
	}
}

// Cancel stops the download. What has arrived stays for the next time.
func (m *Manager) Cancel() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.cancel != nil {
		m.cancel()
	}
}

// Wait returns when the installation has ended.
func (m *Manager) Wait() { m.wg.Wait() }
