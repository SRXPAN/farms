package db

import (
	"context"
	"errors"
	"path/filepath"
	"time"
)

// LockDevice outlives the BUSY row. Provisioning and daily checks run outside
// the publish stage, including when started by a different CLI process.
func (s *Store) LockDevice(id string) (*DaemonLock, error) {
	return AcquireDaemonLock(filepath.Join(s.dir, "device_"+shortHashHex(id, 20)+".lock"))
}

// Restore interrupted, non-submitting sessions only after proving the phone is idle.
// RecoverAndroid already put interrupted submissions into ACTION_REQUIRED.
func (s *Store) recoverBusyDevices(ctx context.Context, now time.Time) error {
	rows, err := s.reader.QueryContext(ctx, "SELECT id FROM android_devices WHERE status='BUSY'")
	if err != nil {
		return err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			return err
		}
		ids = append(ids, id)
	}
	if err = rows.Err(); err != nil {
		return err
	}
	for _, id := range ids {
		owner, err := s.LockDevice(id)
		if errors.Is(err, ErrDaemonAlreadyRunning) {
			continue
		}
		if err != nil {
			return err
		}
		err = s.ReleaseDeviceFromBusy(ctx, id, "ONLINE", "Перервано технічну перевірку", "", nil, nil, now)
		if err = errors.Join(err, owner.Release()); err != nil {
			return err
		}
	}
	return nil
}
