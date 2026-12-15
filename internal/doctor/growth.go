package doctor

import (
	"errors"
	"fmt"

	"farms/internal/config"
	"farms/internal/meta"
)

func growthChecks(c config.Config) []Check {
	g, err := c.Growth()
	auto := Check{Name: "autopilot", Required: true, Status: StatusOK, Detail: fmt.Sprintf("enabled=%t · tick %s · Shield < %d", g.Enabled, g.Tick, g.MinViews)}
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
	return out
}
