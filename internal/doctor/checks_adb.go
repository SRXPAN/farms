package doctor

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"farms/internal/config"
	"farms/internal/toolchain"
)

func checkAndroidTools(ctx context.Context, deps Deps, layout toolchain.Layout, cfg config.Config) []Check {
	androidCfg, _ := cfg.Android()
	specs := []struct {
		name     string
		override string
		args     []string
	}{
		{name: "adb", override: androidCfg.ADBPath, args: []string{"version"}},
		{name: "scrcpy", override: androidCfg.ScrcpyPath, args: []string{"--version"}},
	}

	checks := make([]Check, 0, len(specs)+1)
	for _, spec := range specs {
		checks = append(checks, probeOptionalAndroidTool(ctx, deps, layout, spec.name, spec.override, spec.args...))
	}
	checks = append(checks, checkSingBox(ctx, deps, layout, cfg))
	return checks
}

func checkSingBox(ctx context.Context, deps Deps, layout toolchain.Layout, cfg config.Config) Check {
	sbCfg, err := cfg.SingBox()
	if err != nil {
		return Check{
			Name:     "singbox",
			Status:   StatusWARN,
			Detail:   err.Error(),
			Required: false,
		}
	}
	chk := probeOptionalAndroidTool(ctx, deps, layout, "sing-box", sbCfg.Path, "version")
	chk.Name = "singbox"
	if chk.Status == StatusSKIP {
		chk.Detail = "не встановлено, потрібно лише для проксі телефонів"
	}
	return chk
}

func probeOptionalAndroidTool(ctx context.Context, deps Deps, layout toolchain.Layout, name, override string, args ...string) Check {
	resolved := ""
	if override != "" {
		if !filepath.IsAbs(override) && filepath.Base(override) != override {
			override = filepath.Join(layout.Root, override)
		}
		if st, err := os.Stat(override); err == nil && !st.IsDir() {
			resolved = override
		} else if p, lErr := deps.LookPath(override); lErr == nil {
			resolved = p
		} else {
			return Check{
				Name:     name,
				Status:   StatusWARN,
				Detail:   fmt.Sprintf("%s: виконуваний файл не знайдено", override),
				Required: false,
			}
		}
	} else {
		p, err := deps.LookPath(name)
		if err != nil {
			detail := "не встановлено (опціонально, для Android)"
			switch name {
			case "adb":
				detail = "не встановлено, потрібно лише для телефонів"
			case "scrcpy":
				detail = "не встановлено, потрібно лише щоб бачити екран телефона"
			}
			return Check{
				Name:     name,
				Status:   StatusSKIP,
				Detail:   detail,
				Required: false,
			}
		}
		resolved = p
	}

	target := name
	if override != "" {
		target = resolved
	}
	out, slow, err := runPatiently(ctx, deps, target, args...)
	if slow {
		return Check{Name: name, Status: StatusWARN, Detail: resolved + " · " + slowHint}
	}
	if err != nil {
		return Check{
			Name:     name,
			Status:   StatusWARN,
			Detail:   fmt.Sprintf("%s (помилка запуску: %s)", resolved, formatRunErr(err, out)),
			Required: false,
		}
	}

	tag := ""
	if layout.IsBundledPath(resolved) {
		tag = " [bundled]"
	}
	ver := firstLine(out)
	detail := resolved + tag
	if ver != "" {
		detail = fmt.Sprintf("%s%s (%s)", resolved, tag, ver)
	}
	return Check{
		Name:     name,
		Status:   StatusOK,
		Detail:   detail,
		Required: false,
	}
}
