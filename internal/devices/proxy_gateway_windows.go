//go:build windows

package devices

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"sort"
	"strings"
	"sync"
	"syscall"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Gateway manages a running sing-box child process bound to a Windows Job Object.
type Gateway struct {
	mu         sync.Mutex
	procHandle windows.Handle
	jobHandle  windows.Handle
	stopped    bool
}

// StartSingBox launches `<binPath> run -c <cfgPath>` inside a kill-on-close Windows Job Object.
func StartSingBox(ctx context.Context, binPath, cfgPath string) (*Gateway, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if strings.TrimSpace(binPath) == "" {
		return nil, errors.New("порожній шлях до sing-box")
	}
	if strings.TrimSpace(cfgPath) == "" {
		return nil, errors.New("порожній шлях до конфіга sing-box")
	}
	resolvedExe, err := exec.LookPath(binPath)
	if err != nil {
		return nil, fmt.Errorf("пошук sing-box %q: %w", binPath, err)
	}

	appPtr, err := windows.UTF16PtrFromString(resolvedExe)
	if err != nil {
		return nil, err
	}
	cmdLinePtr, err := windows.UTF16PtrFromString(buildSingBoxCmdLine([]string{resolvedExe, "run", "-c", cfgPath}))
	if err != nil {
		return nil, err
	}
	envBlock := createUnicodeEnvBlock(cleanEnv(""))

	si := windows.StartupInfo{
		Cb: uint32(unsafe.Sizeof(windows.StartupInfo{})),
	}
	var pi windows.ProcessInformation
	flags := uint32(windows.CREATE_SUSPENDED | windows.CREATE_UNICODE_ENVIRONMENT | windows.CREATE_NO_WINDOW)

	if err := windows.CreateProcess(appPtr, cmdLinePtr, nil, nil, false, flags, &envBlock[0], nil, &si, &pi); err != nil {
		return nil, fmt.Errorf("CreateProcess(%s): %w", resolvedExe, err)
	}

	job, jobErr := attachToKillOnCloseJob(pi.Process)
	if jobErr != nil {
		_ = windows.TerminateProcess(pi.Process, 1)
		_ = windows.CloseHandle(pi.Thread)
		_ = windows.CloseHandle(pi.Process)
		return nil, jobErr
	}

	if _, err := windows.ResumeThread(pi.Thread); err != nil {
		_ = windows.TerminateJobObject(job, 1)
		_ = windows.CloseHandle(job)
		_ = windows.CloseHandle(pi.Thread)
		_ = windows.CloseHandle(pi.Process)
		return nil, fmt.Errorf("ResumeThread: %w", err)
	}
	_ = windows.CloseHandle(pi.Thread)

	return &Gateway{
		procHandle: pi.Process,
		jobHandle:  job,
	}, nil
}

// Stop terminates the sing-box Job Object and closes all process handles.
func (g *Gateway) Stop() error {
	if g == nil {
		return nil
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.stopped {
		return nil
	}
	g.stopped = true

	var errs []error
	if g.jobHandle != 0 {
		if err := windows.TerminateJobObject(g.jobHandle, 0); err != nil && !errors.Is(err, windows.ERROR_ACCESS_DENIED) {
			errs = append(errs, err)
		}
		_ = windows.CloseHandle(g.jobHandle)
		g.jobHandle = 0
	}
	if g.procHandle != 0 {
		_, _ = windows.WaitForSingleObject(g.procHandle, 3000)
		_ = windows.CloseHandle(g.procHandle)
		g.procHandle = 0
	}
	return errors.Join(errs...)
}

func attachToKillOnCloseJob(proc windows.Handle) (windows.Handle, error) {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return 0, fmt.Errorf("CreateJobObject: %w", err)
	}
	var info windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	info.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	ret, err := windows.SetInformationJobObject(
		job,
		windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&info)),
		uint32(unsafe.Sizeof(info)),
	)
	if ret == 0 {
		_ = windows.CloseHandle(job)
		return 0, fmt.Errorf("SetInformationJobObject: %w", err)
	}
	if err := windows.AssignProcessToJobObject(job, proc); err != nil {
		_ = windows.CloseHandle(job)
		return 0, fmt.Errorf("AssignProcessToJobObject: %w", err)
	}
	return job, nil
}

func buildSingBoxCmdLine(argv []string) string {
	escaped := make([]string, len(argv))
	for i, arg := range argv {
		escaped[i] = syscall.EscapeArg(arg)
	}
	return strings.Join(escaped, " ")
}

func createUnicodeEnvBlock(env []string) []uint16 {
	sorted := append([]string(nil), env...)
	sort.Slice(sorted, func(i, j int) bool {
		return strings.ToUpper(sorted[i]) < strings.ToUpper(sorted[j])
	})
	var block []uint16
	for _, entry := range sorted {
		if entry == "" {
			continue
		}
		block = append(block, utf16.Encode([]rune(entry))...)
		block = append(block, 0)
	}
	if len(block) == 0 {
		block = append(block, 0)
	}
	block = append(block, 0)
	return block
}
