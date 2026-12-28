package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

const (
	StageCollect = "collect"
	StageProduce = "produce"
	StagePublish = "publish"
)

// StageLease holds an independent per-stage OS lock plus a SQLite lease with periodic heartbeat.
type StageLease struct {
	store      *Store
	file       *DaemonLock
	stage      string
	owner      string
	stop       context.CancelFunc
	done       chan struct{}
	once       sync.Once
	releaseErr error
}

func validStage(stage string) bool {
	return stage == StageCollect || stage == StageProduce || stage == StagePublish
}

// StageLockPath returns an isolated OS lock path next to lockPath for a pipeline stage.
func StageLockPath(lockPath, stage string) string {
	dir := filepath.Dir(lockPath)
	if dir == "" || dir == "." {
		dir = "data"
	}
	return filepath.Join(dir, "stage_"+stage+".lock")
}

// AcquireStageLease acquires an exclusive OS lock and SQLite lease for one independent stage
// (collect, produce, or publish) and refreshes its heartbeat until Release is called.
func (s *Store) AcquireStageLease(ctx context.Context, lockPath, stage string, ttl time.Duration) (*StageLease, error) {
	if !validStage(stage) {
		return nil, fmt.Errorf("невідомий stage %q", stage)
	}
	if ttl <= 0 {
		ttl = 2 * time.Minute
	}
	fileLock, err := AcquireDaemonLock(StageLockPath(lockPath, stage))
	if err != nil {
		return nil, err
	}

	now := time.Now().UTC()
	owner := fmt.Sprintf("pid-%d-%d", os.Getpid(), now.UnixNano())
	acquired := false
	err = s.WithWriteTx(ctx, func(c *sql.Conn) error {
		now = time.Now().UTC() // The single writer may have been occupied longer than the TTL.
		ts := FormatTime(now)
		exp := FormatTime(now.Add(ttl))
		var curOwner, curExp string
		qErr := c.QueryRowContext(ctx, `SELECT owner_id, expires_at FROM stage_leases WHERE stage=?`, stage).Scan(&curOwner, &curExp)
		if qErr != nil && !errors.Is(qErr, sql.ErrNoRows) {
			return qErr
		}
		if qErr == nil {
			if t, pErr := ParseTime(curExp); pErr == nil && t.After(now) && curOwner != owner {
				return ErrDaemonAlreadyRunning
			}
		}
		_, e := c.ExecContext(ctx, `
INSERT INTO stage_leases(stage, owner_id, acquired_at, heartbeat_at, expires_at)
VALUES(?, ?, ?, ?, ?)
ON CONFLICT(stage) DO UPDATE SET
	owner_id=excluded.owner_id,
	acquired_at=excluded.acquired_at,
	heartbeat_at=excluded.heartbeat_at,
	expires_at=excluded.expires_at`, stage, owner, ts, ts, exp)
		if e == nil {
			acquired = true
		}
		return e
	})
	if err != nil || !acquired {
		_ = fileLock.Release()
		if err != nil {
			return nil, err
		}
		return nil, ErrDaemonAlreadyRunning
	}

	hbCtx, cancel := context.WithCancel(context.Background())
	lease := &StageLease{
		store: s,
		file:  fileLock,
		stage: stage,
		owner: owner,
		stop:  cancel,
		done:  make(chan struct{}),
	}
	interval := ttl / 3
	if interval < 50*time.Millisecond {
		interval = 50 * time.Millisecond
	}
	go lease.heartbeat(hbCtx, interval, ttl)
	return lease, nil
}

func (l *StageLease) heartbeat(ctx context.Context, interval, ttl time.Duration) {
	defer close(l.done)
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			hbCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
			_ = l.store.WithWriteTx(hbCtx, func(c *sql.Conn) error {
				now := time.Now().UTC()
				_, err := c.ExecContext(hbCtx,
					`UPDATE stage_leases SET heartbeat_at=?, expires_at=? WHERE stage=? AND owner_id=?`,
					FormatTime(now), FormatTime(now.Add(ttl)), l.stage, l.owner)
				return err
			})
			cancel()
		}
	}
}

// Release stops the heartbeat, removes the SQLite lease row owned by this caller, and unlocks the OS file.
func (l *StageLease) Release() error {
	if l == nil {
		return nil
	}
	l.once.Do(func() {
		l.stop()
		<-l.done
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		dbErr := l.store.WithWriteTx(ctx, func(c *sql.Conn) error {
			_, err := c.ExecContext(ctx, `DELETE FROM stage_leases WHERE stage=? AND owner_id=?`, l.stage, l.owner)
			return err
		})
		fileErr := l.file.Release()
		l.releaseErr = errors.Join(dbErr, fileErr)
	})
	return l.releaseErr
}

// StageLeaseInfo describes the current or expired SQLite lease row for a pipeline stage.
type StageLeaseInfo struct {
	Stage       string `json:"stage"`
	OwnerID     string `json:"owner_id,omitempty"`
	AcquiredAt  string `json:"acquired_at,omitempty"`
	HeartbeatAt string `json:"heartbeat_at,omitempty"`
	ExpiresAt   string `json:"expires_at,omitempty"`
	Active      bool   `json:"active"`
}

var canonicalStages = [3]string{StageCollect, StageProduce, StagePublish}

// ListStageLeases returns stage lease state in canonical order (collect, produce, publish).
func (s *Store) ListStageLeases(ctx context.Context, now time.Time) ([]StageLeaseInfo, error) {
	rows, err := s.reader.QueryContext(ctx, `SELECT stage, owner_id, acquired_at, heartbeat_at, expires_at FROM stage_leases`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	nowStr := FormatTime(now)
	byStage := make(map[string]StageLeaseInfo, len(canonicalStages))
	for rows.Next() {
		var info StageLeaseInfo
		if err := rows.Scan(&info.Stage, &info.OwnerID, &info.AcquiredAt, &info.HeartbeatAt, &info.ExpiresAt); err != nil {
			return nil, err
		}
		info.Active = info.ExpiresAt > nowStr
		byStage[info.Stage] = info
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	out := make([]StageLeaseInfo, len(canonicalStages))
	for i, stage := range canonicalStages {
		if info, ok := byStage[stage]; ok {
			out[i] = info
		} else {
			out[i] = StageLeaseInfo{Stage: stage}
		}
	}
	return out, nil
}

// RecoverExpiredStageLeases removes stale stage_leases rows whose expires_at is at or before now.
func (s *Store) RecoverExpiredStageLeases(ctx context.Context, now time.Time) (int, error) {
	var removed int
	err := s.WithWriteTx(ctx, func(c *sql.Conn) error {
		res, err := c.ExecContext(ctx, `DELETE FROM stage_leases WHERE expires_at <= ?`, FormatTime(now))
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return err
		}
		removed = int(n)
		return nil
	})
	return removed, err
}

// DropStageLeases forgets the owners left behind by a killed window. The caller holds the locks of the system for all
// stages, so none of those owners can be alive: without this the next start waits until their time runs out.
func (s *Store) DropStageLeases(ctx context.Context) error {
	return s.WithWriteTx(ctx, func(c *sql.Conn) error {
		_, err := c.ExecContext(ctx, "DELETE FROM stage_leases")
		return err
	})
}
