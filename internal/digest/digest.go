// Package digest builds the daily farm report and delivers it once per local day.
package digest

import (
	"context"
	"fmt"
	"strings"
	"time"

	"farms/internal/backup"
	"farms/internal/config"
	"farms/internal/db"
	"farms/internal/diskguard"
)

const dayFormat = "2006-01-02"

// Text reports the last 24 hours and the current state. It contains numbers and account IDs only.
func Text(ctx context.Context, store *db.Store, root string, now time.Time) (string, error) {
	d, err := store.Digest(ctx, now.Add(-24*time.Hour), now)
	if err != nil {
		return "", err
	}
	disk := "недоступно"
	if free, err := diskguard.FreeBytes(root); err == nil {
		disk = fmt.Sprintf("%.1f GiB вільно", float64(free)/(1<<30))
	}
	saved := "немає"
	if last, err := backup.Latest(root); err != nil {
		saved = "помилка"
	} else if !last.IsZero() {
		saved = last.In(now.Location()).Format("02.01 15:04")
	}
	shield := fmt.Sprintf("усі акаунти активні (%d)", d.Accounts)
	if len(d.Paused) > 0 {
		shield = fmt.Sprintf("на паузі %d з %d · %s", len(d.Paused), d.Accounts, strings.Join(d.Paused, ", "))
	}
	lines := []string{
		"Звіт за добу · " + now.Format("02.01.2006 15:04"),
		fmt.Sprintf("Створено %d · QC пройшли %d, не пройшли %d", d.Generated, d.Passed, d.Failed),
		fmt.Sprintf("Опубліковано %d public · private %d · unlisted %d · невідомо %d · чернетки %d · у розкладі %d", d.Published, d.Private, d.Unlisted, d.Unknown, d.Drafts, d.Queued),
		fmt.Sprintf("Перегляди %d (%+d) · кліки %d (%+d)", d.Views, d.NewViews, d.Clicks, d.NewClicks),
		"Shield · " + shield,
		fmt.Sprintf("Автопілот · тем %d, без ручного схвалення %d", d.AutoTopics, d.HandsOff),
		fmt.Sprintf("Потрібна увага · на схваленні %d, з помилкою %d, перевірити у Studio %d", d.Review, d.Stuck, d.Check),
	}
	if econ, eErr := store.Economics(ctx, now.UTC().Format("2006-01"), now); eErr == nil {
		var revCents int64
		for _, a := range econ.Accounts {
			revCents += a.CPA + a.Payout
		}
		econLine := fmt.Sprintf("Економіка (%s) · API $%.4f (%d викл.) · дохід $%.2f", econ.Month, float64(econ.API)/1e6, econ.Calls, float64(revCents)/100)
		if econ.Unknown > 0 {
			econLine += fmt.Sprintf(" · незвірених API %d", econ.Unknown)
		}
		lines = append(lines, econLine)
	}
	lines = append(lines, "Диск · "+disk+" · бекап "+saved)
	return strings.Join(lines, "\n"), nil
}

// Loop delivers the report. It is used in quiet mode only.
type Loop struct {
	Store    *db.Store
	Root     string
	Settings config.Digest
	// Live returns the present settings and whether the report is wanted at all. Without it Settings are used.
	Live  func() (config.Digest, bool)
	Send  func(context.Context, string) error
	Alert func(context.Context, string)
	Now   func() time.Time
}

func (l Loop) now() time.Time {
	if l.Now != nil {
		return l.Now()
	}
	return time.Now()
}

// Run checks the clock every minute. A failed delivery is repeated on the next check.
func (l Loop) Run(ctx context.Context) {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		_ = l.Tick(ctx)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// Tick sends the report of the current day once its hour has come. A day is marked only after
// Telegram accepted the message.
func (l Loop) Tick(ctx context.Context) error {
	now := l.now()
	if l.Live != nil {
		settings, wanted := l.Live()
		if !wanted {
			return nil
		}
		l.Settings = settings
	}
	if now.Hour() < l.Settings.Hour {
		return nil
	}
	day := now.Format(dayFormat)
	if sent, err := l.Store.DigestSent(ctx, day); err != nil || sent {
		return err
	}
	text, err := Text(ctx, l.Store, l.Root, now)
	if err != nil {
		return err
	}
	if err := l.Send(ctx, text); err != nil {
		if l.Alert != nil && now.Hour() >= l.Settings.Hour+2 {
			l.Alert(ctx, fmt.Sprintf("Пропущено щоденний звіт за %s (%v)", day, err))
		}
		return err
	}
	return l.Store.MarkDigest(ctx, day, now)
}

// Next returns the time of the next report. An overdue report is due now.
func (l Loop) Next(ctx context.Context) (time.Time, error) {
	now := l.now()
	if l.Live != nil {
		l.Settings, _ = l.Live()
	}
	due := time.Date(now.Year(), now.Month(), now.Day(), l.Settings.Hour, 0, 0, 0, now.Location())
	if now.Before(due) {
		return due, nil
	}
	sent, err := l.Store.DigestSent(ctx, now.Format(dayFormat))
	if err != nil {
		return time.Time{}, err
	}
	if sent {
		return due.AddDate(0, 0, 1), nil
	}
	return now, nil
}
