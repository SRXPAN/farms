package cloudart

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"sync"
	"time"
)

// Store keeps everything the worker has to know after a restart. Every change names the state it starts from.
type Store interface {
	CloudWork(ctx context.Context) ([]Order, error)
	CloudOrder(ctx context.Context, id string) (Order, error)
	CloudCalls(ctx context.Context, order string) ([]Call, error)
	// CloudClaim reserves the price and counts the call in one transaction, or refuses with ErrLimit or ErrTime.
	CloudClaim(ctx context.Context, c Call, reserve int64, now time.Time) error
	CloudCall(ctx context.Context, c Call, from CallState) error
	CloudPlan(ctx context.Context, order string, calls []Call) error
	CloudMove(ctx context.Context, id string, from, to State, note string, now time.Time) error
	CloudGiven(ctx context.Context, id string, uploads map[string]Upload) error
	CloudFits(ctx context.Context, id string, neck [2]int, fits []Call, now time.Time) error
	CloudLoseSending(ctx context.Context) (int, error)
}

// Provider is the part of the cloud the worker needs.
type Provider interface {
	Prices(ctx context.Context) (draw, edit int64, err error)
	Give(ctx context.Context, png []byte, now time.Time) (Upload, error)
	Send(ctx context.Context, prompt string, seed int64, images []string) (ticket, error)
	Status(ctx context.Context, address string) (over bool, reason string, err error)
	Result(ctx context.Context, address string) ([]byte, error)
	Cancel(ctx context.Context, address string) error
	Find(ctx context.Context, model string, seed int64, since time.Time) (string, []byte, error)
}

// Fit is what the local check says about one drawing.
type Fit struct {
	OK    bool     `json:"ok"`
	Why   string   `json:"why"`
	Poses []string `json:"poses"`
}

// Cut makes layers of the drawings on this computer.
type Cut func(ctx context.Context, o Order, base string, calls []Call) (neck [2]int, fits map[string]Fit, err error)

const (
	lostAfter  = 20 * time.Minute // longer than the provider keeps a request that has not started, plus the work itself
	priceFresh = time.Hour
)

// Engine is the only place that talks to the provider about orders. One runs for a farm.
type Engine struct {
	Store Store
	Cloud Provider
	Cut   Cut
	Root  string
	Now   func() time.Time
	Say   func(level, text string)

	mu     sync.Mutex
	wake   chan struct{}
	priced map[string]time.Time
	asked  map[string]time.Time // the next look for a lost answer
}

func New(store Store, cloud Provider, cut Cut, root string, say func(level, text string)) *Engine {
	return &Engine{Store: store, Cloud: cloud, Cut: cut, Root: root, Now: time.Now, Say: say, wake: make(chan struct{}, 1), priced: map[string]time.Time{}, asked: map[string]time.Time{}}
}

func NewID(prefix string) string {
	raw := make([]byte, 6)
	_, _ = rand.Read(raw)
	return prefix + hex.EncodeToString(raw)
}

func newSeed() int64 {
	raw := make([]byte, 8)
	_, _ = rand.Read(raw)
	return int64(binary.BigEndian.Uint64(raw)%2_000_000_000) + 1
}

// Plan prepares one more attempt of a part.
func Plan(o Order, p Part, attempt int) Call {
	return Call{ID: NewID("cc_"), Order: o.ID, Part: p.Name, Attempt: attempt, State: Planned, Prompt: o.Ask(p), Seed: newSeed()}
}

// Kick asks the worker to look now.
func (e *Engine) Kick() {
	select {
	case e.wake <- struct{}{}:
	default:
	}
}

// Run works until the program closes. Requests a dead process was sending have an unknown result from the start.
func (e *Engine) Run(ctx context.Context) {
	if n, err := e.Store.CloudLoseSending(ctx); err == nil && n > 0 {
		e.Say("warn", "Хмарні малюнки: програму було закрито під час надсилання, результат звіряється з fal.ai")
	}
	for ctx.Err() == nil {
		busy, calm := e.Tick(ctx)
		wait := time.Minute
		if busy {
			wait = 2 * time.Second
			if !calm {
				wait = 15 * time.Second
			}
		}
		select {
		case <-ctx.Done():
		case <-e.wake:
		case <-time.After(wait):
		}
	}
}

// TryHold stops the rounds until the returned function is called. It is refused while a round goes on.
func (e *Engine) TryHold() (func(), bool) {
	if !e.mu.TryLock() {
		return nil, false
	}
	return e.mu.Unlock, true
}

// Tick does one round. busy tells that some order still works, calm that the provider answered well.
func (e *Engine) Tick(ctx context.Context) (busy, calm bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	orders, err := e.Store.CloudWork(ctx)
	if err != nil {
		return true, false
	}
	calm = true
	for _, o := range orders {
		if err := e.step(ctx, o); err != nil && ctx.Err() == nil {
			calm = false
			var t *Trouble
			if errors.As(err, &t) && (t.Kind == "key" || t.Kind == "money") || errors.Is(err, ErrNotSent) {
				_ = e.Store.CloudMove(ctx, o.ID, o.State, o.State, err.Error(), e.Now())
			} else if !errors.As(err, &t) && !errors.Is(err, ErrLost) && !errors.Is(err, ErrChanged) {
				e.Say("warn", "Хмарні малюнки: "+err.Error())
			}
		}
	}
	return len(orders) > 0, calm
}

func (e *Engine) step(ctx context.Context, o Order) error {
	calls, err := e.Store.CloudCalls(ctx, o.ID)
	if err != nil {
		return err
	}
	if o.State == Check {
		return e.check(ctx, o, calls)
	}
	var first error
	keep := func(err error) {
		if first == nil {
			first = err
		}
	}
	for i := range calls {
		switch c := &calls[i]; {
		case c.State == Sent:
			keep(e.follow(ctx, o, c))
		case c.State == Unknown:
			keep(e.search(ctx, o, c))
		case c.State == Planned && (o.State == Stop || !o.Until.After(e.Now())):
			c.State, c.EndedAt, c.Reason = Canceled, e.Now(), "Зупинено до надсилання"
			if o.State != Stop {
				c.Reason = ErrTime.Error()
			}
			keep(e.Store.CloudCall(ctx, *c, Planned))
		}
	}
	if first != nil {
		return first
	}
	if o.State != Stop {
		if err := e.send(ctx, o, calls); err != nil {
			return err
		}
	}
	return e.close(ctx, o)
}

// send starts what the limits and the provider allow. The price is checked again, because the owner agreed with a number.
func (e *Engine) send(ctx context.Context, o Order, calls []Call) error {
	active := 0
	for _, c := range calls {
		if c.State == Sent || c.State == Unknown || c.State == Sending {
			active++
		}
	}
	for i := range calls {
		c := &calls[i]
		if c.State != Planned || active >= Parallel {
			continue
		}
		if e.Now().Sub(e.priced[o.ID]) > priceFresh {
			draw, edit, err := e.Cloud.Prices(ctx)
			if err != nil {
				return err
			}
			if draw > o.PriceDraw || edit > o.PriceEdit {
				return e.Store.CloudMove(ctx, o.ID, o.State, Stop, "fal.ai підвищив ціну. Перегляньте нову оцінку й погодьте її", e.Now())
			}
			e.priced[o.ID] = e.Now()
		}
		pictures := o.Refs
		if c.Part != TrialPart {
			pictures = []string{o.Base}
		}
		links, err := e.give(ctx, &o, pictures)
		if err != nil {
			return err
		}
		_, reserve := o.Cost(len(links))
		if err = e.Store.CloudClaim(ctx, *c, reserve, e.Now()); err != nil {
			if errors.Is(err, ErrLimit) || errors.Is(err, ErrTime) {
				c.State, c.EndedAt, c.Reason = Canceled, e.Now(), err.Error()
				if err = e.Store.CloudCall(ctx, *c, Planned); err != nil {
					return err
				}
				continue
			}
			return err
		}
		c.State, c.Spent, c.Reserve, c.SentAt = Sending, true, reserve, e.Now()
		got, err := e.Cloud.Send(ctx, c.Prompt, c.Seed, links)
		var t *Trouble
		switch {
		case err == nil:
			c.State, c.Provider, c.StatusURL, c.ResultURL, c.CancelURL = Sent, got.ID, got.Status, got.Result, got.Cancel
		case errors.Is(err, ErrNotSent) || errors.As(err, &t) && (t.Kind == "busy" || t.Kind == "key" || t.Kind == "money"):
			// Refused before any work: the only case when the reserve returns.
			c.State, c.Spent, c.Reserve, c.SentAt = Planned, false, 0, time.Time{}
		case errors.As(err, &t):
			c.State, c.Reason, c.EndedAt = Failed, t.Text, e.Now()
			err = nil
		default:
			c.State, c.Reason = Unknown, "Відповідь загублено, звіряємо з fal.ai"
			err = nil
		}
		// The answer must be kept even when the program is being closed right now.
		if saved := e.Store.CloudCall(context.WithoutCancel(ctx), *c, Sending); saved != nil {
			return saved
		}
		if err != nil {
			return err
		}
		if c.State == Sent || c.State == Unknown {
			active++
		}
	}
	if o.Note != "" && active > 0 {
		return e.Store.CloudMove(ctx, o.ID, o.State, o.State, "", e.Now())
	}
	return nil
}

// give puts approved pictures at the provider once a day.
func (e *Engine) give(ctx context.Context, o *Order, pictures []string) ([]string, error) {
	links := []string{}
	for _, sha := range pictures {
		up, ok := o.Uploads[sha]
		if !ok || !up.Until.After(e.Now()) {
			raw, err := Open(Dir(e.Root, o.ID), sha)
			if err != nil {
				return nil, &Trouble{"key", err.Error()}
			}
			if up, err = e.Cloud.Give(ctx, raw, e.Now()); err != nil {
				return nil, err
			}
			if o.Uploads == nil {
				o.Uploads = map[string]Upload{}
			}
			o.Uploads[sha] = up
			if err = e.Store.CloudGiven(ctx, o.ID, o.Uploads); err != nil {
				return nil, err
			}
		}
		links = append(links, up.URL)
	}
	return links, nil
}

// follow asks about a request by its ID and takes the result once.
func (e *Engine) follow(ctx context.Context, o Order, c *Call) error {
	if o.State == Stop && !c.Asked {
		if err := e.Cloud.Cancel(ctx, c.CancelURL); err != nil && !errors.Is(err, ErrGone) {
			return err
		}
		c.Asked = true
		if err := e.Store.CloudCall(ctx, *c, Sent); err != nil {
			return err
		}
	}
	over, reason, err := e.Cloud.Status(ctx, c.StatusURL)
	if errors.Is(err, ErrGone) {
		over, reason, err = true, "fal.ai вже не пам’ятає цього запиту", nil
	}
	if err != nil || !over {
		return err
	}
	if reason != "" {
		c.State, c.Reason = Failed, reason
		if c.Asked && reason == "Зупинено" {
			c.State = Canceled
		}
		return e.end(ctx, c, Sent)
	}
	raw, err := e.Cloud.Result(ctx, c.ResultURL)
	return e.receive(ctx, o, c, Sent, raw, err)
}

func (e *Engine) receive(ctx context.Context, o Order, c *Call, from CallState, raw []byte, err error) error {
	var t *Trouble
	if errors.As(err, &t) && t.Kind == "words" {
		c.State, c.Reason = Failed, t.Text
		return e.end(ctx, c, from)
	}
	if err != nil {
		return err // the picture is still there, the next round takes it
	}
	if err = Received(raw); err != nil {
		c.State, c.Reason = Failed, err.Error()
		return e.end(ctx, c, from)
	}
	if c.SHA, err = Keep(Dir(e.Root, o.ID), raw); err != nil {
		return errors.New("не вдалося записати малюнок, перевірте місце на диску")
	}
	c.State, c.Reason = Made, ""
	return e.end(ctx, c, from)
}

func (e *Engine) end(ctx context.Context, c *Call, from CallState) error {
	c.EndedAt = e.Now()
	return e.Store.CloudCall(ctx, *c, from)
}

// search looks for a request whose answer was lost. It is never sent again by itself.
func (e *Engine) search(ctx context.Context, o Order, c *Call) error {
	if e.Now().Before(e.asked[c.ID]) {
		return nil
	}
	e.asked[c.ID] = e.Now().Add(15 * time.Second)
	model := Edit
	if c.Part == TrialPart && len(o.Refs) == 0 {
		model = Draw
	}
	id, raw, err := e.Cloud.Find(ctx, model, c.Seed, c.SentAt)
	if id != "" {
		c.Provider = id
		return e.receive(ctx, o, c, Unknown, raw, err)
	}
	if !errors.Is(err, ErrGone) {
		return err // no answer from the provider is not an answer that it knows nothing
	}
	last := c.SentAt
	if c.EndedAt.After(last) { // a restored copy: the request may have been sent up to that moment
		last = c.EndedAt
	}
	if e.Now().Sub(last) > lostAfter {
		delete(e.asked, c.ID)
		c.State, c.Reason = Lost, "fal.ai не показує цього запиту. Він порахований як витрачений і сам не повториться"
		return e.end(ctx, c, Unknown)
	}
	return nil
}
