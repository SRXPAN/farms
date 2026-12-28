// Package cloudart orders drawings of a character from a cloud model and turns them into a pack of the library. The
// order, its limits and every request live in SQLite, so a closed window, a restart or a lost answer changes nothing.
package cloudart

import (
	"errors"
	"strings"
	"time"
)

type State string

const (
	Draft   State = "DRAFT"   // the reference and the description are still being chosen
	Trial   State = "TRIAL"   // trial drawings are being made
	Pick    State = "PICK"    // the owner chooses the character
	Batch   State = "BATCH"   // the drawings of the set are being made
	Check   State = "CHECK"   // layers are being cut on this computer
	Review  State = "REVIEW"  // the owner looks at the set
	Done    State = "DONE"    // the set is in the library
	Stop    State = "STOP"    // the cloud is being asked to stop
	Stopped State = "STOPPED" // the cloud has confirmed that nothing works any more
)

// Works reports whether the background worker has something to do.
func (s State) Works() bool { return s == Trial || s == Batch || s == Check || s == Stop }

type CallState string

const (
	Planned  CallState = "PLANNED"
	Sending  CallState = "SENDING"
	Sent     CallState = "SENT"
	Unknown  CallState = "UNKNOWN" // the request may have been taken, the answer is lost
	Made     CallState = "DONE"
	Failed   CallState = "FAILED"
	Lost     CallState = "LOST" // the provider knows nothing about it: spent, never repeated by itself
	Canceled CallState = "CANCELED"
)

// Over reports whether the cloud does not work on the request any more.
func (s CallState) Over() bool { return s == Made || s == Failed || s == Lost || s == Canceled }

// Consent is one decision of the owner: how much more may be spent, seen before anything was sent.
type Consent struct {
	Stage   string `json:"stage"`
	Calls   int    `json:"calls"`
	Micro   int64  `json:"micro"`
	Minutes int    `json:"minutes"`
	At      string `json:"at"`
}

type Order struct {
	ID        string            `json:"id"`
	Brand     string            `json:"brand_id"`
	Character string            `json:"character"`
	Name      string            `json:"name"`
	Look      string            `json:"look"`
	State     State             `json:"state"`
	Refs      []string          `json:"refs"` // SHA-256 of cleaned pictures
	Outfits   []string          `json:"outfits"`
	Uploads   map[string]Upload `json:"-"` // short-lived addresses of our pictures at the provider
	Consents  []Consent         `json:"consents"`
	MaxCalls  int               `json:"max_calls"`
	MaxMicro  int64             `json:"max_micro"`
	Until     time.Time         `json:"until,omitzero"`
	PriceDraw int64             `json:"-"` // micro-USD for a megapixel
	PriceEdit int64             `json:"-"`
	Base      string            `json:"base"` // SHA-256 of the chosen trial drawing
	Neck      int               `json:"neck"` // chosen by the owner, 0 is found by the program
	NeckX     int               `json:"neck_x"`
	NeckY     int               `json:"neck_y"`
	Edition   string            `json:"edition"`
	Note      string            `json:"note"`
	ClosedAt  time.Time         `json:"closed_at,omitzero"`
	CreatedAt time.Time         `json:"created_at"`
}

type Upload struct {
	URL   string    `json:"url"`
	Until time.Time `json:"until"`
}

type Call struct {
	ID        string    `json:"id"`
	Order     string    `json:"-"`
	Part      string    `json:"part"`
	Attempt   int       `json:"attempt"`
	State     CallState `json:"state"`
	Spent     bool      `json:"spent"`
	Reserve   int64     `json:"reserve_micro"`
	Prompt    string    `json:"-"`
	Seed      int64     `json:"-"`
	Provider  string    `json:"-"`
	StatusURL string    `json:"-"`
	ResultURL string    `json:"-"`
	CancelURL string    `json:"-"`
	Asked     bool      `json:"-"` // a stop was asked for
	SHA       string    `json:"sha256"`
	Fit       string    `json:"fit"`
	Poses     []string  `json:"poses,omitempty"`
	Reason    string    `json:"reason"`
	SentAt    time.Time `json:"sent_at,omitzero"`
	EndedAt   time.Time `json:"ended_at,omitzero"`
}

// Used is what the order has already taken from its limits. A sent request counts whatever became of it.
func Used(calls []Call) (n int, micro int64) {
	for _, c := range calls {
		if c.Spent {
			n++
			micro += c.Reserve
		}
	}
	return n, micro
}

// Errors of a limit. They stop the sending, never the reading of what is already made.
var (
	ErrLimit   = errors.New("межу замовлення вичерпано, потрібна нова згода")
	ErrTime    = errors.New("час замовлення вичерпано, потрібна нова згода")
	ErrChanged = errors.New("замовлення змінилося в іншому вікні, оновіть сторінку")
)

const (
	Wide, High = 768, 912 // the proportions of the canvas of a mascot, a little under one megapixel
	Parallel   = 2        // a new account of the provider works on two requests at a time
	MaxRefs    = 3
	MaxTrials  = 6
	Again      = 2 // attempts of one part without a question to the owner
)

func megapixels(w, h int) int64 { return int64((w*h + 999_999) / 1_000_000) }

// Cost of one drawing. The provider names the price of a megapixel and does not say whether it also counts the pictures
// given to it, so the likely price has only the result and the reserve has everything, both rounded up.
func (o Order) Cost(inputs int) (likely, reserve int64) {
	price := o.PriceDraw
	if inputs > 0 {
		price = o.PriceEdit
	}
	return price * megapixels(Wide, High), price * (megapixels(Wide, High) + int64(inputs))
}

// Quote is the estimate the owner sees and agrees with.
type Quote struct {
	Stage   string `json:"stage"`
	Calls   int    `json:"calls"` // with the spare ones for bad drawings
	Spare   int    `json:"spare"`
	Likely  int64  `json:"likely_micro"`
	Most    int64  `json:"most_micro"`
	Minutes int    `json:"minutes"`
}

// Trials estimates the first drawings.
func (o Order) Trials(count int) Quote {
	likely, most := o.Cost(len(o.Refs))
	return Quote{Stage: "trial", Calls: count, Likely: likely * int64(count), Most: most * int64(count), Minutes: 30}
}

// Set estimates the drawings of the set with a quarter of spare ones for a second attempt.
func (o Order) Set(parts int) Quote {
	spare := (parts + 3) / 4
	likely, most := o.Cost(1)
	return Quote{Stage: "batch", Calls: parts + spare, Spare: spare, Likely: likely * int64(parts), Most: most * int64(parts+spare), Minutes: 60}
}

// Describe checks the words that go to the provider.
func Describe(v string) (string, error) {
	v = strings.Join(strings.Fields(v), " ")
	if n := len([]rune(v)); n < 3 || n > 500 {
		return "", errors.New("опишіть персонажа: від 3 до 500 знаків")
	}
	if low := strings.ToLower(v); strings.Contains(low, "://") || strings.Contains(v, "@") || strings.Contains(v, `:\`) {
		return "", errors.New("опис іде до зовнішнього сервісу: приберіть адреси, пошту й шляхи")
	}
	return v, nil
}
