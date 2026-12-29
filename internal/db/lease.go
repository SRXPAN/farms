package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// ErrLeaseLost is a worker that came back after another one had taken its job over: its result is not written.
var ErrLeaseLost = errors.New("задачу вже виконує інший прохід")

type leaseKey struct{}

// Leased marks the work of one pass. The result of a job is saved only while the job belongs to this pass.
func Leased(ctx context.Context, boot string) context.Context {
	return context.WithValue(ctx, leaseKey{}, boot)
}

// stillMine is asked inside the transaction that saves the result. A job at rest has no owner.
func stillMine(ctx context.Context, conn *sql.Conn, table EntityTable, id string) error {
	boot, _ := ctx.Value(leaseKey{}).(string)
	if boot == "" {
		return nil
	}
	var owner string
	err := conn.QueryRowContext(ctx, fmt.Sprintf("SELECT coalesce(worker_boot_id,'') FROM %s WHERE id=?", string(table)), id).Scan(&owner)
	if errors.Is(err, sql.ErrNoRows) {
		return nil // the write itself says that the job is gone
	}
	if err != nil {
		return err
	}
	if owner != "" && owner != boot {
		return fmt.Errorf("%s/%s: %w", table, id, ErrLeaseLost)
	}
	return nil
}
