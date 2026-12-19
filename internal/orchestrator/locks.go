// Package orchestrator manages resource semaphore pools and lock ordering rules
// to prevent VRAM OOMs and deadlocks across concurrent workers.
package orchestrator

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
)

var (
	// ErrLockWaitTimeout indicates the caller context expired while waiting for a resource pool slot.
	ErrLockWaitTimeout = errors.New("тайм-аут очікування вільного слота ресурсу")
	// ErrInvalidLockCombination indicates an invalid lock set (e.g. combining exclusive GPU/CPU pools with other locks).
	ErrInvalidLockCombination = errors.New("неприпустима комбінація блокувань ресурсів")
)

// LockKind identifies one of the 5 core semaphore pools.
type LockKind string

const (
	KindGPU       LockKind = "gpu"
	KindCPURender LockKind = "cpu_render"
	KindBrowser   LockKind = "browser"
	KindADBDevice LockKind = "adb_device"
	KindProxy     LockKind = "proxy"
)

// LockKey identifies a specific resource slot to acquire.
type LockKey struct {
	Kind LockKind
	ID   string
}

// GPULock returns the exclusive GPU semaphore key (GPU_LOCK=1).
func GPULock() LockKey { return LockKey{Kind: KindGPU} }

// CPURenderLock returns the exclusive CPU render semaphore key (CPU_RENDER_POOL=2).
func CPURenderLock() LockKey { return LockKey{Kind: KindCPURender} }

// BrowserLock returns the browser pool semaphore key (BROWSER_POOL=2).
func BrowserLock() LockKey { return LockKey{Kind: KindBrowser} }

// ADBDeviceLock returns the per-device Android ADB lock key.
func ADBDeviceLock(serial string) LockKey { return LockKey{Kind: KindADBDevice, ID: serial} }

// ProxyLock returns the per-proxy lock key serializing rotation and usage.
func ProxyLock(proxyID string) LockKey { return LockKey{Kind: KindProxy, ID: proxyID} }

func lockRank(k LockKind) int {
	switch k {
	case KindGPU, KindCPURender:
		return 0
	case KindBrowser:
		return 10
	case KindADBDevice:
		return 20
	case KindProxy:
		return 30
	default:
		return 100
	}
}

// The UI and the scheduler create their own pools. This counter observes
// successful acquisitions across pools in this process, never queued waiters.
var heldGPU atomic.Int64

func GPUInUse() bool { return heldGPU.Load() > 0 }

// Pools owns the 5 concurrency semaphores of the factory core.
type Pools struct {
	gpu       chan struct{}
	cpuRender chan struct{}
	browser   chan struct{}

	mu      sync.Mutex
	adb     map[string]chan struct{}
	proxies map[string]chan struct{}
}

// NewPools creates semaphore pools with default capacities (1 GPU, 2 CPU render, 2 browser).
func NewPools(gpuCap, cpuRenderCap, browserCap int) *Pools {
	if gpuCap <= 0 {
		gpuCap = 1
	}
	if cpuRenderCap <= 0 {
		cpuRenderCap = 2
	}
	if browserCap <= 0 {
		browserCap = 2
	}
	return &Pools{
		gpu:       make(chan struct{}, gpuCap),
		cpuRender: make(chan struct{}, cpuRenderCap),
		browser:   make(chan struct{}, browserCap),
		adb:       make(map[string]chan struct{}),
		proxies:   make(map[string]chan struct{}),
	}
}

// AcquireOrdered acquires all requested resource locks in strict deadlock-free order
// (BROWSER_POOL -> ADB_DEVICE_LOCKS -> PROXY_LOCKS), rejecting combinations involving
// exclusive pools (GPU_LOCK / CPU_RENDER_POOL). Returns a release function that frees
// acquired locks in reverse order.
func (p *Pools) AcquireOrdered(ctx context.Context, keys ...LockKey) (func(), error) {
	if len(keys) == 0 {
		return func() {}, nil
	}

	normalized, err := normalizeLockKeys(keys)
	if err != nil {
		return nil, err
	}

	acquired := make([]chan struct{}, 0, len(normalized))
	rollback := func() {
		for i := len(acquired) - 1; i >= 0; i-- {
			<-acquired[i]
		}
	}

	for _, key := range normalized {
		ch := p.channelFor(key)
		select {
		case ch <- struct{}{}:
			acquired = append(acquired, ch)
		case <-ctx.Done():
			rollback()
			return nil, fmt.Errorf("%w (%s:%s): %v", ErrLockWaitTimeout, key.Kind, key.ID, ctx.Err())
		}
	}

	gpu := normalized[0].Kind == KindGPU
	if gpu {
		heldGPU.Add(1)
	}
	var once sync.Once
	return func() {
		once.Do(func() {
			rollback()
			if gpu {
				heldGPU.Add(-1)
			}
		})
	}, nil
}

func normalizeLockKeys(keys []LockKey) ([]LockKey, error) {
	seen := make(map[LockKey]struct{}, len(keys))
	out := make([]LockKey, 0, len(keys))
	hasExclusive := false

	for _, k := range keys {
		k.ID = strings.TrimSpace(k.ID)
		switch k.Kind {
		case KindGPU, KindCPURender:
			hasExclusive = true
			k.ID = ""
		case KindBrowser:
			k.ID = ""
		case KindADBDevice, KindProxy:
			if k.ID == "" {
				return nil, fmt.Errorf("%w: порожній ID для %s", ErrInvalidLockCombination, k.Kind)
			}
		default:
			return nil, fmt.Errorf("%w: невідомий тип %q", ErrInvalidLockCombination, k.Kind)
		}

		if _, ok := seen[k]; ok {
			continue
		}
		seen[k] = struct{}{}
		out = append(out, k)
	}

	if hasExclusive && len(out) > 1 {
		return nil, fmt.Errorf("%w: GPU_LOCK та CPU_RENDER_POOL є ексклюзивними", ErrInvalidLockCombination)
	}

	sort.Slice(out, func(i, j int) bool {
		ri, rj := lockRank(out[i].Kind), lockRank(out[j].Kind)
		if ri != rj {
			return ri < rj
		}
		return out[i].ID < out[j].ID
	})
	return out, nil
}

func (p *Pools) channelFor(key LockKey) chan struct{} {
	switch key.Kind {
	case KindGPU:
		return p.gpu
	case KindCPURender:
		return p.cpuRender
	case KindBrowser:
		return p.browser
	case KindADBDevice:
		p.mu.Lock()
		defer p.mu.Unlock()
		ch, ok := p.adb[key.ID]
		if !ok {
			ch = make(chan struct{}, 1)
			p.adb[key.ID] = ch
		}
		return ch
	case KindProxy:
		p.mu.Lock()
		defer p.mu.Unlock()
		ch, ok := p.proxies[key.ID]
		if !ok {
			ch = make(chan struct{}, 1)
			p.proxies[key.ID] = ch
		}
		return ch
	default:
		return nil
	}
}
