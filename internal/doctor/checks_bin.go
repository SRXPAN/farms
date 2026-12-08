package doctor

import (
	"context"
	"fmt"
	"time"
)

type binSpec struct {
	name     string
	args     []string
	required bool
}

var binarySpecs = []binSpec{
	{name: "ffmpeg", args: []string{"-version"}, required: true},
	{name: "ffprobe", args: []string{"-version"}, required: true},
	{name: "exiftool", args: []string{"-ver"}, required: true},
	{name: "yt-dlp", args: []string{"--version"}, required: true},
	{name: "uv", args: []string{"--version"}, required: true},
	{name: "git", args: []string{"--version"}, required: false},
	{name: "node", args: []string{"--version"}, required: false},
}

func checkBinaries(ctx context.Context, deps Deps) []Check {
	checks := make([]Check, 0, len(binarySpecs)+1)

	for _, spec := range binarySpecs {
		checks = append(checks, probeBinary(ctx, deps, spec))
	}

	checks = append(checks, Check{
		Name:     "camoufox",
		Status:   StatusSKIP,
		Detail:   "перевіряється в адаптері camoufox_browser (Фаза 3)",
		Required: false,
	})

	return checks
}

func probeBinary(ctx context.Context, deps Deps, spec binSpec) Check {
	path, err := deps.LookPath(spec.name)
	if err != nil {
		st := StatusWARN
		if spec.required {
			st = StatusFAIL
		}
		return Check{
			Name:     spec.name,
			Status:   st,
			Detail:   "не знайдено в PATH",
			Required: spec.required,
		}
	}

	runCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	out, err := deps.Run(runCtx, spec.name, spec.args...)
	ver := firstLine(out)
	if err != nil {
		st := StatusWARN
		if spec.required {
			st = StatusFAIL
		}
		return Check{
			Name:     spec.name,
			Status:   st,
			Detail:   fmt.Sprintf("%s (помилка запуску: %s)", path, formatRunErr(err, out)),
			Required: spec.required,
		}
	}

	if spec.name == "yt-dlp" {
		if msg, stale := checkYtDlpFreshness(ver, deps.Now()); stale {
			return Check{
				Name:     spec.name,
				Status:   StatusWARN,
				Detail:   fmt.Sprintf("%s (%s) — %s", path, ver, msg),
				Required: spec.required,
			}
		}
	}

	detail := path
	if ver != "" {
		detail = fmt.Sprintf("%s (%s)", path, ver)
	}
	return Check{
		Name:     spec.name,
		Status:   StatusOK,
		Detail:   detail,
		Required: spec.required,
	}
}

func checkYtDlpFreshness(ver string, now time.Time) (string, bool) {
	if len(ver) < 10 {
		return "не вдалося розпізнати дату версії yt-dlp", true
	}
	parsed, err := time.Parse("2006.01.02", ver[:10])
	if err != nil {
		return "не вдалося розпізнати дату версії yt-dlp", true
	}
	if now.Sub(parsed) > 60*24*time.Hour {
		return "застаріла версія, виконай `yt-dlp -U`", true
	}
	return "", false
}
