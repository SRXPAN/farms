package llm

import (
	"context"
	"errors"
	"sync/atomic"
)

// ErrAttempts stops the work on one text whose shared number of requests is spent.
var ErrAttempts = errors.New("вичерпано спільний ліміт запитів на один сценарій")

// Attempts is one budget of requests for several prompts about the same text.
type Attempts struct{ left, used atomic.Int64 }

// NewAttempts allows n requests.
func NewAttempts(n int64) *Attempts {
	a := &Attempts{}
	a.left.Store(n)
	return a
}

// Used is the number of requests really sent.
func (a *Attempts) Used() int { return int(a.used.Load()) }

type attemptsKey struct{}

// WithAttempts counts every request made with ctx, corrections included. Answers from the cache are free.
func WithAttempts(ctx context.Context, a *Attempts) context.Context {
	return context.WithValue(ctx, attemptsKey{}, a)
}

func takeAttempt(ctx context.Context) error {
	a, _ := ctx.Value(attemptsKey{}).(*Attempts)
	if a == nil {
		return nil
	}
	if a.left.Add(-1) < 0 {
		return ErrAttempts
	}
	a.used.Add(1)
	return nil
}
