package doctor

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"farms/internal/config"
	"farms/internal/toolchain"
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

func checkBinaries(ctx context.Context, deps Deps, layout toolchain.Layout) []Check {
	tasks := make([]func() []Check, 0, len(binarySpecs)+4)
	for _, spec := range binarySpecs {
		spec := spec
		tasks = append(tasks, func() []Check { return []Check{probeBinary(ctx, deps, layout, spec)} })
	}
	tasks = append(tasks,
		func() []Check { return []Check{checkYtRuntime(ctx, deps)} },
		func() []Check { return []Check{checkFonts(layout)} },
		func() []Check { return []Check{checkPPOCR(layout.Root)} },
	)
	if deps.ProbeBrowser != nil {
		tasks = append(tasks, func() []Check {
			if deps.Installed && !hasAdapter(layout.Root, "publisher", "camoufox_browser") {
				return []Check{{Name: "camoufox", Status: StatusSKIP, Detail: extraHint}}
			}
			detail, err := deps.ProbeBrowser(ctx)
			c := Check{Name: "camoufox", Status: StatusOK, Required: true, Detail: detail}
			if err != nil {
				c.Detail = err.Error()
				c.Status = StatusFAIL
			}
			return []Check{c}
		})
	}
	return runGroups(maxDoctorWorkers, tasks)
}

func checkPPOCR(root string) Check {
	c := Check{Name: "ppocr", Status: StatusOK, Detail: "PP-OCRv3 · CPU · SHA-256"}
	if err := toolchain.CheckPPOCR(root); err != nil {
		c.Status, c.Detail = StatusWARN, "Перевірте модель · scripts/ensure_ppocr.py --check"
		if errors.Is(err, os.ErrNotExist) {
			c.Status, c.Detail = StatusSKIP, "Без підказок · scripts/ensure_ppocr.py"
		}
	}
	return c
}

func probeBinary(ctx context.Context, deps Deps, layout toolchain.Layout, spec binSpec) Check {
	if deps.Installed && notShipped[spec.name] {
		spec.required = false
	}
	path, err := deps.LookPath(spec.name)
	if err != nil && deps.Installed {
		if notShipped[spec.name] {
			return Check{Name: spec.name, Status: StatusSKIP, Detail: extraHint}
		}
		return Check{Name: spec.name, Status: StatusFAIL, Detail: installHint, Required: true}
	}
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

	out, slow, err := runPatiently(ctx, deps, spec.name, spec.args...)
	if slow {
		return Check{Name: spec.name, Status: StatusWARN, Detail: path + " · " + slowHint, Required: spec.required}
	}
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

	tag := ""
	if layout.IsBundledPath(path) {
		tag = " [bundled]"
	}

	if spec.name == "yt-dlp" {
		if msg, stale := checkYtDlpFreshness(ver, deps.Now()); stale {
			return Check{
				Name:     spec.name,
				Status:   StatusWARN,
				Detail:   fmt.Sprintf("%s%s (%s) — %s", path, tag, ver, msg),
				Required: spec.required,
			}
		}
	}

	detail := path + tag
	if ver != "" {
		detail = fmt.Sprintf("%s%s (%s)", path, tag, ver)
	}
	return Check{
		Name:     spec.name,
		Status:   StatusOK,
		Detail:   detail,
		Required: spec.required,
	}
}

func checkFonts(layout toolchain.Layout) Check {
	fonts, err := layout.FontFiles()
	if err != nil {
		return Check{
			Name:     "fonts",
			Status:   StatusWARN,
			Detail:   fmt.Sprintf("помилка читання %s: %v", layout.FontsDir, err),
			Required: false,
		}
	}
	if len(fonts) == 0 {
		return Check{
			Name:     "fonts",
			Status:   StatusWARN,
			Detail:   fmt.Sprintf("не знайдено .ttf/.otf шрифтів у %s (потрібно для субтитрів Фази 2)", layout.FontsDir),
			Required: false,
		}
	}
	return Check{
		Name:     "fonts",
		Status:   StatusOK,
		Detail:   fmt.Sprintf("%d шрифт(ів) у %s (%s)", len(fonts), layout.FontsDir, strings.Join(fonts, ", ")),
		Required: false,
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

func checkPotProvider(ctx context.Context, deps Deps, cfg config.Config) Check {
	potURL, err := cfg.PotProviderURL()
	if err != nil {
		return Check{
			Name:     "bgutil:pot",
			Status:   StatusWARN,
			Detail:   err.Error(),
			Required: false,
		}
	}
	if potURL == "" {
		return Check{
			Name:     "bgutil:pot",
			Status:   StatusSKIP,
			Detail:   "YTDLP_POT_PROVIDER_URL не задано (опціонально)",
			Required: false,
		}
	}
	probeCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	code, getErr := deps.HTTPGet(probeCtx, potURL)
	if getErr == nil && code > 0 && code < 500 {
		return Check{
			Name:     "bgutil:pot",
			Status:   StatusOK,
			Detail:   fmt.Sprintf("%s (HTTP %d)", potURL, code),
			Required: false,
		}
	}
	return Check{
		Name:     "bgutil:pot",
		Status:   StatusWARN,
		Detail:   "bgutil недоступний, yt-dlp працює з прямим fallback",
		Required: false,
	}
}
