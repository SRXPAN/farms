package programs

import (
	"os/exec"
	"syscall"

	"golang.org/x/sys/windows"
)

// Hide keeps a console program from opening its window.
func Hide(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
}

// Desktop reports whether a window of this process can be seen: a service of Windows has no screen.
func Desktop() bool {
	var session uint32
	return windows.ProcessIdToSessionId(windows.GetCurrentProcessId(), &session) == nil && session != 0
}
