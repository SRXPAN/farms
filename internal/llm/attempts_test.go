package llm

import (
	"context"
	"errors"
	"testing"
)

// Several prompts about one text share one number of requests.
func TestAttemptsAreShared(t *testing.T) {
	a := NewAttempts(2)
	ctx := WithAttempts(context.Background(), a)
	if takeAttempt(ctx) != nil || takeAttempt(ctx) != nil {
		t.Fatal("the budget is smaller than promised")
	}
	if err := takeAttempt(ctx); !errors.Is(err, ErrAttempts) || a.Used() != 2 {
		t.Fatal(err, a.Used())
	}
	if err := takeAttempt(context.Background()); err != nil {
		t.Fatal("other work is limited too", err)
	}
}
