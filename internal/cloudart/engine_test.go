package cloudart_test

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"farms/internal/cloudart"
	"farms/internal/cloudart/testkit"
	"farms/internal/db"
)

// farm is one order, a simulator of the provider and a clock. Not one request leaves this computer.
type farm struct {
	t     *testing.T
	root  string
	store *db.Store
	fal   *testkit.Fal
	now   time.Time
	order cloudart.Order
	fits  map[string]cloudart.Fit
	mu    sync.Mutex
}

func start(t *testing.T) *farm {
	f := &farm{t: t, root: t.TempDir(), fal: testkit.New(), now: time.Now().Truncate(time.Second), fits: map[string]cloudart.Fit{}}
	store, err := db.Open(filepath.Join(f.root, "factory.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close(); f.fal.Close() })
	f.store = store
	if err = store.MigrateDir(t.Context(), filepath.Join("..", "..", "migrations")); err != nil {
		t.Fatal(err)
	}
	brand, err := store.CreateBrand(t.Context(), db.Brand{Slug: "eco", Name: "Eco", Niche: "tech", Language: "en-US", MarketCountry: "US", TargetTimezone: "UTC"}, f.now)
	if err != nil {
		t.Fatal(err)
	}
	f.order = cloudart.Order{ID: "art_000000000001", Brand: brand.ID, Character: "drawn_1", Name: "Дракон", Look: "a small violet dragon", PriceDraw: 10_000, PriceEdit: 10_000}
	if err = store.CloudDraft(t.Context(), f.order, f.now); err != nil {
		t.Fatal(err)
	}
	return f
}

func (f *farm) clock() time.Time {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.now
}

func (f *farm) later(d time.Duration) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.now = f.now.Add(d)
}

// engine is a fresh worker, as after a restart of the program.
func (f *farm) engine() *cloudart.Engine {
	cloud := cloudart.NewFal(func() (string, func(string) string) { return testkit.Key, f.fal.Address })
	cut := func(_ context.Context, _ cloudart.Order, _ string, calls []cloudart.Call) ([2]int, map[string]cloudart.Fit, error) {
		out := map[string]cloudart.Fit{}
		for _, c := range calls {
			fit, ok := f.fits[c.Part]
			if !ok {
				fit = cloudart.Fit{OK: true}
			}
			out[c.Part] = fit
		}
		return [2]int{320, 494}, out, nil
	}
	e := cloudart.New(f.store, cloud, cut, f.root, func(string, string) {})
	e.Now = f.clock
	return e
}

func (f *farm) agree(stage string, limit int, parts ...string) {
	f.t.Helper()
	o := f.get()
	o.PriceDraw, o.PriceEdit = 10_000, 10_000
	last := map[string]int{}
	for _, c := range f.calls() {
		last[c.Part] = c.Attempt
	}
	var calls []cloudart.Call
	for _, name := range parts {
		p, ok := o.PartOf(name)
		if name == cloudart.TrialPart {
			p, ok = cloudart.Part{Name: name}, true
		}
		if !ok {
			f.t.Fatal("no part ", name)
		}
		last[name]++
		calls = append(calls, cloudart.Plan(o, p, last[name]))
	}
	if err := f.store.CloudAgree(f.t.Context(), o, o.State, cloudart.Consent{Stage: stage, Calls: limit, Micro: int64(limit) * 20_000, Minutes: 30}, calls, f.clock()); err != nil {
		f.t.Fatal(err)
	}
}

func (f *farm) get() cloudart.Order {
	o, err := f.store.CloudOrder(f.t.Context(), f.order.ID)
	if err != nil {
		f.t.Fatal(err)
	}
	return o
}

func (f *farm) calls() []cloudart.Call {
	calls, err := f.store.CloudCalls(f.t.Context(), f.order.ID)
	if err != nil {
		f.t.Fatal(err)
	}
	return calls
}

func (f *farm) count(state cloudart.CallState) (n int) {
	for _, c := range f.calls() {
		if c.State == state {
			n++
		}
	}
	return n
}

func (f *farm) run(e *cloudart.Engine, ticks int) {
	for range ticks {
		e.Tick(f.t.Context())
		f.later(20 * time.Second)
	}
}

// picked brings an order to the choice of a character without a word about the batch.
func (f *farm) picked() {
	f.t.Helper()
	f.agree("trial", 1, "trial")
	f.run(f.engine(), 5)
	if err := f.store.CloudPick(f.t.Context(), f.order.ID, f.calls()[0].ID, f.clock()); err != nil {
		f.t.Fatal(err)
	}
}

func many(n int) []string { return strings.Fields(strings.Repeat("trial ", n)) }

func TestOneLimitForTheWholeOrder(t *testing.T) {
	f := start(t)
	f.agree("trial", 2, many(5)...)
	for range 4 { // every round is a restarted program
		f.run(f.engine(), 4)
	}
	n, micro := cloudart.Used(f.calls())
	if f.fal.Taken() != 2 || n != 2 || micro != 20_000 || f.count(cloudart.Made) != 2 || f.count(cloudart.Canceled) != 3 || f.get().State != cloudart.Pick {
		t.Fatal(f.fal.Taken(), n, micro, f.calls())
	}
	// A new consent adds exactly what was agreed, and the old rest does not grow.
	f.agree("trial", 1, many(3)...)
	f.run(f.engine(), 6)
	if o := f.get(); f.fal.Taken() != 3 || o.MaxCalls != 3 || o.ClosedAt.IsZero() || len(o.Consents) != 2 {
		t.Fatal(f.fal.Taken(), o)
	}
}

func TestTwoWorkersCannotSpendTwice(t *testing.T) {
	f := start(t)
	f.agree("trial", 3, many(6)...)
	var wg sync.WaitGroup
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			e := f.engine()
			for range 12 {
				e.Tick(t.Context())
			}
		}()
	}
	wg.Wait()
	f.run(f.engine(), 4)
	if f.fal.Taken() != 3 || f.count(cloudart.Made) != 3 {
		t.Fatal(f.fal.Taken(), f.calls())
	}
}

func TestLostAnswerIsFoundAndNotSentAgain(t *testing.T) {
	f := start(t)
	f.fal.Lose = 1
	f.agree("trial", 2, many(2)...)
	e := f.engine()
	f.fal.Set(func(s *testkit.Fal) { s.Hold = true })
	f.run(e, 3)
	if f.count(cloudart.Unknown) != 1 || f.fal.Taken() != 2 {
		t.Fatal(f.calls())
	}
	f.fal.Set(func(s *testkit.Fal) { s.Hold = false })
	f.run(f.engine(), 4)
	if f.fal.Taken() != 2 || f.count(cloudart.Made) != 2 || f.get().State != cloudart.Pick {
		t.Fatal(f.fal.Taken(), f.calls())
	}
}

func TestInvisibleRequestStaysSpent(t *testing.T) {
	f := start(t)
	f.fal.Lose, f.fal.Hidden = 1, true
	f.agree("trial", 2, many(1)...)
	f.run(f.engine(), 10)
	if f.count(cloudart.Unknown) != 1 {
		t.Fatal("given up too early: ", f.calls())
	}
	f.later(20 * time.Minute)
	f.run(f.engine(), 2)
	n, _ := cloudart.Used(f.calls())
	if f.count(cloudart.Lost) != 1 || n != 1 || f.fal.Taken() != 1 || f.get().Note == "" {
		t.Fatal(f.calls(), f.get())
	}
}

func TestProgramDiesWhileSending(t *testing.T) {
	f := start(t)
	f.agree("trial", 2, many(1)...)
	c := f.calls()[0]
	if err := f.store.CloudClaim(t.Context(), c, 10_000, f.clock()); err != nil {
		t.Fatal(err)
	}
	if err := f.store.CloudClaim(t.Context(), c, 10_000, f.clock()); !errors.Is(err, cloudart.ErrChanged) {
		t.Fatal("claimed twice: ", err)
	}
	// The provider took the request, the program did not live to hear it.
	cloud := cloudart.NewFal(func() (string, func(string) string) { return testkit.Key, f.fal.Address })
	if _, err := cloud.Send(t.Context(), c.Prompt, c.Seed, nil); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 1500*time.Millisecond)
	defer cancel()
	f.engine().Run(ctx)
	f.run(f.engine(), 2)
	if f.fal.Taken() != 1 || f.count(cloudart.Made) != 1 {
		t.Fatal(f.fal.Taken(), f.calls())
	}
}

func TestStopWaitsForTheProvider(t *testing.T) {
	f := start(t)
	f.fal.Hold = true
	f.agree("trial", 5, many(5)...)
	e := f.engine()
	f.run(e, 2)
	if f.fal.Active() != 2 || f.get().ClosedAt != (time.Time{}) {
		t.Fatal("two at a time, not ", f.fal.Active())
	}
	if err := f.store.CloudMove(t.Context(), f.order.ID, cloudart.Trial, cloudart.Stop, "", f.clock()); err != nil {
		t.Fatal(err)
	}
	f.fal.Set(func(s *testkit.Fal) { s.Down = true })
	f.run(e, 3)
	if o := f.get(); o.State != cloudart.Stop || !o.ClosedAt.IsZero() {
		t.Fatal("stopped without a confirmation: ", o.State)
	}
	if err := f.store.CloudDelete(t.Context(), f.order.ID); err == nil {
		t.Fatal("an order with working requests was deleted")
	}
	f.fal.Set(func(s *testkit.Fal) { s.Down = false })
	f.run(f.engine(), 3) // after a restart
	if o := f.get(); o.State != cloudart.Stopped || o.ClosedAt.IsZero() || f.fal.Active() != 0 || f.fal.Cancels != 2 || f.fal.Taken() != 2 || f.count(cloudart.Canceled) != 5 {
		t.Fatal(o.State, f.fal.Active(), f.fal.Cancels, f.calls())
	}
}

func TestRefusalsBeforeAnyWork(t *testing.T) {
	f := start(t)
	f.agree("trial", 1, many(1)...)
	e := f.engine()
	for _, code := range []int{401, 403, 429} {
		f.fal.Set(func(s *testkit.Fal) { s.Refuse = code })
		f.run(e, 1)
		if n, _ := cloudart.Used(f.calls()); n != 0 || f.fal.Taken() != 0 || f.count(cloudart.Planned) != 1 {
			t.Fatal(code, f.calls())
		}
	}
	if f.get().Note == "" {
		t.Fatal("no reason for the owner")
	}
	f.run(e, 4)
	if f.fal.Taken() != 1 || f.count(cloudart.Made) != 1 || f.get().Note != "" {
		t.Fatal(f.calls(), f.get().Note)
	}
	// A server error does not tell whether the request was taken, so it is looked for, not repeated.
	f.agree("trial", 1, many(1)...)
	f.fal.Set(func(s *testkit.Fal) { s.Refuse = 500 })
	f.run(e, 1)
	if f.count(cloudart.Unknown) != 1 || f.fal.Taken() != 1 {
		t.Fatal(f.calls())
	}
}

func TestNoConnectionSpendsNothing(t *testing.T) {
	f := start(t)
	f.agree("trial", 1, many(1)...)
	broken := cloudart.NewFal(func() (string, func(string) string) {
		return testkit.Key, func(string) string { return "http://127.0.0.1:1/x" }
	})
	if _, err := broken.Send(t.Context(), "x", 1, nil); !errors.Is(err, cloudart.ErrNotSent) {
		t.Fatal(err)
	}
	f.fal.Set(func(s *testkit.Fal) { s.Down = true })
	f.run(f.engine(), 2)
	if n, _ := cloudart.Used(f.calls()); n != 0 {
		t.Fatal("spent without a price check")
	}
}
