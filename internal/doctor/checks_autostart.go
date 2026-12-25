package doctor

import (
	"context"
	"runtime"
	"strings"
)

// checkAutostart warns when both the desktop shell (HKCU Run) and the scheduled task start the farm
// at logon: two copies compete for the scheduler lock and the port.
func checkAutostart(ctx context.Context, deps Deps) Check {
	c := Check{Name: "autostart"}
	if runtime.GOOS != "windows" || deps.Run == nil {
		c.Status, c.Detail = StatusSKIP, "лише Windows"
		return c
	}
	runKeys, _ := deps.Run(ctx, "reg", "query", `HKCU\Software\Microsoft\Windows\CurrentVersion\Run`)
	shell := strings.Contains(strings.ToLower(runKeys), "frankenstein.exe")
	_, taskErr := deps.Run(ctx, "schtasks", "/Query", "/TN", "Farm Workbench")
	task := taskErr == nil
	switch {
	case shell && task:
		c.Status = StatusWARN
		c.Detail = "увімкнено два автозапуски: Frankenstein і завдання «Farm Workbench». Залиште один " +
			"(scripts\\uninstall_autostart.ps1 або перемикач у налаштуваннях програми)"
	case shell:
		c.Status, c.Detail = StatusOK, "Frankenstein (трей)"
	case task:
		c.Status, c.Detail = StatusOK, "завдання Windows «Farm Workbench»"
	default:
		c.Status, c.Detail = StatusSKIP, "автозапуск не налаштовано"
	}
	return c
}
