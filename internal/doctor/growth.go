package doctor

import (
	"errors"
	"fmt"
	"strings"

	"farms/internal/config"
	"farms/internal/meta"
	"farms/internal/tracker"
)

func growthChecks(c config.Config) []Check {
	g, err := c.Growth()
	auto := Check{Name: "autopilot", Required: true, Status: StatusOK, Detail: fmt.Sprintf("%s · цикл %s · захист до %d переглядів", map[bool]string{true: "увімкнено", false: "вимкнено"}[g.Enabled], g.Tick, g.MinViews)}
	if err != nil {
		auto.Status = StatusFAIL
		auto.Detail = err.Error()
	}
	d, err := c.Digest()
	digest := Check{Name: "telegram:digest", Required: true, Status: StatusOK, Detail: fmt.Sprintf("quiet=%t · звіт о %02d:00", d.Quiet, d.Hour)}
	if err != nil {
		digest.Status, digest.Detail = StatusFAIL, err.Error()
	} else if !d.Quiet {
		digest.Detail = "режим тиші вимкнено, звіт за командою /digest"
	}
	out := []Check{auto, digest}
	tr, trErr := tracker.New(c)
	trCheck := Check{Name: "tracker", Status: StatusSKIP, Detail: "трекер не налаштовано (опціонально)"}
	if trErr != nil {
		trCheck.Status, trCheck.Detail = StatusWARN, trErr.Error()
	} else if tr.Origin != "" {
		trCheck.Status, trCheck.Detail = StatusOK, tr.Origin+" (налаштовано, без мережевого запиту)"
	}
	out = append(out, trCheck)
	for _, platform := range []string{"instagram", "threads"} {
		check := Check{Name: "meta:" + platform, Status: StatusOK, Detail: "конфігурація наявна, без мережевого запиту"}
		if _, err := meta.New(c, platform); err != nil {
			check.Status = StatusWARN
			if errors.Is(err, meta.ErrDisabled) {
				check.Status = StatusSKIP
			}
			check.Detail = err.Error()
		}
		out = append(out, check)
	}
	for _, stock := range [][2]string{{"stocks:pexels", "PEXELS_API_KEY"}, {"stocks:pixabay", "PIXABAY_API_KEY"}} {
		sc := Check{Name: stock[0], Status: StatusSKIP, Detail: stock[1] + " не задано (опціонально)"}
		if raw, ok := c.LookupSecret(stock[1]); ok && strings.TrimSpace(raw) != "" {
			sc.Status = StatusOK
			sc.Detail = stock[1] + " налаштовано (легальний B-roll)"
		}
		out = append(out, sc)
	}
	syncCheck := Check{Name: "backup:sync", Status: StatusSKIP, Detail: "BACKUP_SYNC_CMD не налаштовано (опціонально)"}
	if raw, ok := c.LookupSecret("BACKUP_SYNC_CMD"); ok && strings.TrimSpace(raw) != "" {
		syncCheck.Status = StatusOK
		syncCheck.Detail = "BACKUP_SYNC_CMD налаштовано (виконується після backup)"
	}
	out = append(out, syncCheck)
	return out
}
