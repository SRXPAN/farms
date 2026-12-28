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
	digest := Check{Name: "telegram:digest", Required: true, Status: StatusOK, Detail: fmt.Sprintf("quiet=%t · звіт о %02d:00 · %s", d.Quiet, d.Hour, map[bool]string{true: "час ПК", false: d.Zone}[d.Zone == ""])}
	if err != nil {
		digest.Status, digest.Detail = StatusFAIL, err.Error()
	} else if !d.Enabled {
		digest.Detail = "щоденний звіт вимкнено, він доступний за командою /digest"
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
	fal := Check{Name: "art:fal", Status: StatusSKIP, Detail: "FAL_API_KEY не задано (опціонально)"}
	if raw, ok := c.LookupSecret("FAL_API_KEY"); ok && strings.TrimSpace(raw) != "" {
		fal.Status, fal.Detail = StatusOK, "FAL_API_KEY налаштовано (малюнки персонажа, лише після згоди)"
	}
	if _, err := c.FalAPI(); err != nil {
		fal.Status, fal.Detail = StatusWARN, err.Error()
	}
	out = append(out, fal)
	syncCheck := Check{Name: "backup:sync", Status: StatusSKIP, Detail: "BACKUP_SYNC_CMD не налаштовано (опціонально)"}
	if raw, ok := c.LookupSecret("BACKUP_SYNC_CMD"); ok && strings.TrimSpace(raw) != "" {
		syncCheck.Status = StatusOK
		syncCheck.Detail = "BACKUP_SYNC_CMD налаштовано (виконується після backup)"
	}
	out = append(out, syncCheck)
	hcCheck := Check{Name: "healthchecks", Status: StatusSKIP, Detail: "HEALTHCHECKS_*_URL не задано (опціонально)"}
	hcCycle, _ := c.LookupSecret("HEALTHCHECKS_CYCLE_URL")
	hcBackup, _ := c.LookupSecret("HEALTHCHECKS_BACKUP_URL")
	if strings.TrimSpace(hcCycle) != "" || strings.TrimSpace(hcBackup) != "" {
		bad := (strings.TrimSpace(hcCycle) != "" && !strings.HasPrefix(strings.ToLower(strings.TrimSpace(hcCycle)), "https://")) ||
			(strings.TrimSpace(hcBackup) != "" && !strings.HasPrefix(strings.ToLower(strings.TrimSpace(hcBackup)), "https://"))
		if bad {
			hcCheck.Status, hcCheck.Detail = StatusWARN, "URL Healthchecks має починатися з https:// (значення приховано)"
		} else {
			hcCheck.Status, hcCheck.Detail = StatusOK, "Healthchecks налаштовано (URL приховано)"
		}
	}
	out = append(out, hcCheck, checkResearch(c))
	resticCheck := Check{Name: "backup:restic", Status: StatusSKIP, Detail: "RESTIC_REPOSITORY не задано (опціонально)"}
	repo, _ := c.LookupSecret("RESTIC_REPOSITORY")
	pwFile, _ := c.LookupSecret("RESTIC_PASSWORD_FILE")
	if strings.TrimSpace(repo) != "" || strings.TrimSpace(pwFile) != "" {
		if strings.TrimSpace(repo) == "" || strings.TrimSpace(pwFile) == "" {
			resticCheck.Status, resticCheck.Detail = StatusWARN, "задайте обидві змінні: RESTIC_REPOSITORY і RESTIC_PASSWORD_FILE"
		} else {
			resticCheck.Status, resticCheck.Detail = StatusOK, "restic налаштовано (пароль із файла)"
		}
	}
	out = append(out, resticCheck)
	return out
}
