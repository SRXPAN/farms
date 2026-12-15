// Package shield pauses publishing on consecutive low reach, without inferring the cause.
package shield

import (
	"context"
	"fmt"
	"time"

	"farms/internal/db"
)

type Alerts interface {
	Notify(context.Context, string, string, string)
}

func Check(ctx context.Context, s *db.Store, bot Alerts, id string, minViews int, now time.Time) error {
	views, err := s.CheckHealth(ctx, id, minViews, now)
	if err == nil && len(views) > 0 && bot != nil {
		bot.Notify(ctx, "shield:"+id, fmt.Sprintf("Shadowban Shield · %s · перегляди за 24 год %v нижче порога каналу. Перевірте доступність і дані Studio. Пауза 48 год. Зняти вручну /reset %s", id, views, id), "")
	}
	return err
}
