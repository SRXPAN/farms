package update

import (
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

func hide(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
}

// waitExit returns true once the process has ended. more says whether to go on waiting.
func waitExit(pid int, more func() bool) bool {
	h, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(pid))
	if err != nil {
		return true // there is no such process any more
	}
	defer windows.CloseHandle(h)
	for {
		if state, err := windows.WaitForSingleObject(h, 200); err == nil && state == windows.WAIT_OBJECT_0 {
			return true
		}
		if !more() {
			return false
		}
	}
}

// window is a started Frankenstein.exe with everything it starts itself.
type window struct {
	cmd  *exec.Cmd
	job  windows.Handle
	gone chan struct{}
}

// openWindow starts the window in a job without limits: it outlives the switch, a failed version is ended as a whole.
func openWindow(exe string, args ...string) (*window, error) {
	cmd := exec.Command(exe, args...)
	cmd.Dir = filepath.Dir(exe)
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_SUSPENDED | windows.CREATE_NEW_PROCESS_GROUP}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	w := &window{cmd: cmd, gone: make(chan struct{})}
	if job, err := windows.CreateJobObject(nil, nil); err == nil {
		w.job = job
		if h, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, uint32(cmd.Process.Pid)); err == nil {
			_ = windows.AssignProcessToJobObject(job, h)
			_ = windows.CloseHandle(h)
		}
	}
	if err := resume(cmd.Process.Pid); err != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return nil, err
	}
	go func() { _ = cmd.Wait(); close(w.gone) }()
	return w, nil
}

// resume lets the only thread of a suspended process go.
func resume(pid int) error {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPTHREAD, 0)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(snap)
	entry := windows.ThreadEntry32{Size: uint32(28)}
	for err = windows.Thread32First(snap, &entry); err == nil; err = windows.Thread32Next(snap, &entry) {
		if entry.OwnerProcessID != uint32(pid) {
			continue
		}
		h, err := windows.OpenThread(windows.THREAD_SUSPEND_RESUME, false, entry.ThreadID)
		if err != nil {
			return err
		}
		_, err = windows.ResumeThread(h)
		_ = windows.CloseHandle(h)
		return err
	}
	return err
}

func (w *window) alive() bool {
	select {
	case <-w.gone:
		return false
	default:
		return true
	}
}

// end stops the window, its core and the programs of the core.
func (w *window) end() {
	if w.job != 0 {
		_ = windows.TerminateJobObject(w.job, 1)
	}
	_ = w.cmd.Process.Kill()
	select {
	case <-w.gone:
	case <-time.After(10 * time.Second):
	}
	w.free()
}

func (w *window) free() {
	if w.job != 0 {
		_ = windows.CloseHandle(w.job)
		w.job = 0
	}
}

const (
	runOnce    = `Software\Microsoft\Windows\CurrentVersion\RunOnce`
	uninstall  = `Software\Microsoft\Windows\CurrentVersion\Uninstall\Frankenstein`
	onceLimit  = 260 // Windows ignores a longer command
	oncePrefix = "FrankensteinUpdate-"
)

// onNextLogon has Windows finish an interrupted switch even when the program itself can no longer start.
func onNextLogon(root string, on bool) {
	key, _, err := registry.CreateKey(registry.CURRENT_USER, runOnce, registry.SET_VALUE)
	if err != nil {
		return
	}
	defer key.Close()
	name := oncePrefix + mark(root)
	command := `"` + Helper(root) + `" update resume --root "` + root + `"`
	if on && len([]rune(command)) <= onceLimit {
		_ = key.SetStringValue(name, command)
	} else if !on {
		_ = key.DeleteValue(name)
	}
}

// showVersion keeps «Програми та засоби» of Windows honest about the installed version.
func showVersion(program, version string) error {
	key, err := registry.OpenKey(registry.CURRENT_USER, uninstall, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return nil // the program was not put here by Setup
	}
	defer key.Close()
	where, _, err := key.GetStringValue("InstallLocation")
	if err != nil || !strings.EqualFold(filepath.Clean(strings.Trim(where, `"`)), filepath.Clean(program)) {
		return nil
	}
	return key.SetStringValue("DisplayVersion", version)
}
