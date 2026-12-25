package doctor

import (
	"context"
	"runtime"
	"strings"
)

// AutostartInfo describes the detected Windows autostart mechanism and any conflict warnings.
type AutostartInfo struct {
	Mode     string `json:"mode"`
	Label    string `json:"label"`
	Headless bool   `json:"headless"`
	Detail   string `json:"detail"`
	Warning  string `json:"warning,omitempty"`
}

const (
	autostartTaskName    = "Farm Workbench"
	autostartServiceName = "FarmWorkbench"
)

// AutostartMode inspects HKCU Run, Scheduled Task XML, and Windows Service registration.
func AutostartMode(ctx context.Context, deps Deps) AutostartInfo {
	if runtime.GOOS != "windows" || deps.Run == nil {
		return AutostartInfo{
			Mode:   "none",
			Label:  "Не налаштовано",
			Detail: "лише Windows",
		}
	}

	runKeys, _ := deps.Run(ctx, "reg", "query", `HKCU\Software\Microsoft\Windows\CurrentVersion\Run`)
	hasShell := strings.Contains(strings.ToLower(runKeys), "frankenstein.exe")

	taskXML, taskErr := deps.Run(ctx, "schtasks", "/Query", "/TN", autostartTaskName, "/XML")
	hasTask := taskErr == nil
	taskHeadless := hasTask && isHeadlessTaskXML(taskXML)

	svcOut, svcErr := deps.Run(ctx, "sc", "query", autostartServiceName)
	hasService := svcErr == nil && !strings.Contains(strings.ToLower(svcOut), "1060")

	var active []AutostartInfo
	if hasService {
		active = append(active, AutostartInfo{
			Mode:     "service",
			Label:    "Service · служба Windows",
			Headless: true,
			Detail:   "служба Windows «FarmWorkbench» (headless: без Camoufox і AMD AMF)",
		})
	}
	if hasTask {
		if taskHeadless {
			active = append(active, AutostartInfo{
				Mode:     "headless_s4u",
				Label:    "Headless S4U · без сесії",
				Headless: true,
				Detail:   "завдання Windows «Farm Workbench» (Headless S4U: без Camoufox і AMD AMF)",
			})
		} else {
			active = append(active, AutostartInfo{
				Mode:     "at_logon",
				Label:    "AtLogOn · після входу",
				Headless: false,
				Detail:   "завдання Windows «Farm Workbench» (AtLogOn)",
			})
		}
	}
	if hasShell {
		active = append(active, AutostartInfo{
			Mode:     "frankenstein",
			Label:    "Frankenstein · трей",
			Headless: false,
			Detail:   "Frankenstein (трей)",
		})
	}

	if len(active) == 0 {
		return AutostartInfo{
			Mode:   "none",
			Label:  "Не налаштовано",
			Detail: "автозапуск не налаштовано",
		}
	}
	info := active[0]
	if len(active) > 1 {
		names := make([]string, 0, len(active))
		for _, a := range active {
			names = append(names, a.Label)
		}
		info.Warning = "увімкнено кілька автозапусків: " + strings.Join(names, ", ") +
			". Залиште один (scripts\\uninstall_autostart.ps1 або перемикач у налаштуваннях програми)"
	}
	return info
}

func isHeadlessTaskXML(xml string) bool {
	lower := strings.ToLower(xml)
	return strings.Contains(lower, "<logontype>s4u</logontype>")
}

// checkAutostart warns when multiple autostart mechanisms launch the farm simultaneously.
func checkAutostart(ctx context.Context, deps Deps) Check {
	c := Check{Name: "autostart"}
	if runtime.GOOS != "windows" || deps.Run == nil {
		c.Status, c.Detail = StatusSKIP, "лише Windows"
		return c
	}
	info := AutostartMode(ctx, deps)
	switch {
	case info.Warning != "":
		c.Status, c.Detail = StatusWARN, info.Warning
	case info.Mode == "none":
		c.Status, c.Detail = StatusSKIP, info.Detail
	default:
		c.Status, c.Detail = StatusOK, info.Detail
	}
	return c
}
