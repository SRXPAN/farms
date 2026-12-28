package config

import (
	"strconv"
	"time"
)

// BackupEvery is the time between two copies of the database: a day unless the owner has chosen from an hour to a month.
func (c Config) BackupEvery() time.Duration {
	n, err := strconv.Atoi(c.Value("BACKUP_EVERY_HOURS"))
	if err != nil || n < 1 || n > 720 {
		n = 24
	}
	return time.Duration(n) * time.Hour
}
