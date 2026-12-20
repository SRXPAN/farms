// Package allocator plans regional posting quotas from measured profit and reach.
package allocator

import (
	"context"
	"errors"
	"time"

	"farms/internal/db"
)

type Service struct {
	Store       *db.Store
	DefaultMode string
	Now         func() time.Time
}

func (s Service) Preview(ctx context.Context) (db.AllocationPlan, error) {
	return s.plan(ctx, db.AllocationPreview)
}

func (s Service) Apply(ctx context.Context) (db.AllocationPlan, error) {
	return s.plan(ctx, db.AllocationApply)
}

func (s Service) RunDaily(ctx context.Context) (db.AllocationPlan, error) {
	return s.plan(ctx, db.AllocationDaily)
}

func (s Service) plan(ctx context.Context, op db.AllocationOperation) (db.AllocationPlan, error) {
	if s.Store == nil {
		return db.AllocationPlan{}, errors.New("сховище розподілу не підключене")
	}
	clock := s.Now
	if clock == nil {
		clock = time.Now
	}
	return s.Store.PlanAllocation(ctx, clock().UTC(), s.DefaultMode, op, calculate)
}
