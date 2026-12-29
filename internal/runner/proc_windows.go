//go:build windows

package runner

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"sort"
	"strings"
	"sync"
	"syscall"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

// createProcMu serializes pipe creation + CreateProcess + child handle closure
// so concurrent spawns never cross-inherit inheritable pipe descriptors.
var createProcMu sync.Mutex

type managedProc struct {
	stdin  *os.File
	stdout *os.File
	stderr *os.File

	killMu     sync.Mutex
	procHandle windows.Handle
	jobHandle  windows.Handle
	killed     bool
	waited     bool
}

func spawnManaged(argv []string, workdir string, env []string) (*managedProc, error) {
	if len(argv) == 0 {
		return nil, fmt.Errorf("порожня команда запуску")
	}
	resolvedExe, err := exec.LookPath(argv[0])
	if err != nil {
		return nil, fmt.Errorf("пошук виконуваного файлу %q: %w", argv[0], err)
	}

	appPtr, err := windows.UTF16PtrFromString(resolvedExe)
	if err != nil {
		return nil, err
	}
	cmdLinePtr, err := windows.UTF16PtrFromString(buildCommandLine(argv))
	if err != nil {
		return nil, err
	}
	var dirPtr *uint16
	if strings.TrimSpace(workdir) != "" {
		dirPtr, err = windows.UTF16PtrFromString(workdir)
		if err != nil {
			return nil, err
		}
	}
	envBlock := createUnicodeEnvBlock(env)

	createProcMu.Lock()
	defer createProcMu.Unlock()

	sa := windows.SecurityAttributes{
		Length:        uint32(unsafe.Sizeof(windows.SecurityAttributes{})),
		InheritHandle: 1,
	}

	var stdinR, stdinW, stdoutR, stdoutW, stderrR, stderrW windows.Handle
	if err := windows.CreatePipe(&stdinR, &stdinW, &sa, 0); err != nil {
		return nil, fmt.Errorf("CreatePipe(stdin): %w", err)
	}
	if err := windows.CreatePipe(&stdoutR, &stdoutW, &sa, 0); err != nil {
		_ = windows.CloseHandle(stdinR)
		_ = windows.CloseHandle(stdinW)
		return nil, fmt.Errorf("CreatePipe(stdout): %w", err)
	}
	if err := windows.CreatePipe(&stderrR, &stderrW, &sa, 0); err != nil {
		_ = windows.CloseHandle(stdinR)
		_ = windows.CloseHandle(stdinW)
		_ = windows.CloseHandle(stdoutR)
		_ = windows.CloseHandle(stdoutW)
		return nil, fmt.Errorf("CreatePipe(stderr): %w", err)
	}

	closeChildEnds := func() {
		_ = windows.CloseHandle(stdinR)
		_ = windows.CloseHandle(stdoutW)
		_ = windows.CloseHandle(stderrW)
	}
	closeParentEnds := func() {
		_ = windows.CloseHandle(stdinW)
		_ = windows.CloseHandle(stdoutR)
		_ = windows.CloseHandle(stderrR)
	}

	// Ensure parent ends are never inherited by the child or other spawns.
	for _, h := range []windows.Handle{stdinW, stdoutR, stderrR} {
		if err := windows.SetHandleInformation(h, windows.HANDLE_FLAG_INHERIT, 0); err != nil {
			closeChildEnds()
			closeParentEnds()
			return nil, fmt.Errorf("SetHandleInformation: %w", err)
		}
	}

	// Name the three handles: without the list the child also takes the pipe of any program that os/exec starts right now.
	own := []windows.Handle{stdinR, stdoutW, stderrW}
	attrs, err := windows.NewProcThreadAttributeList(1)
	if err == nil {
		defer attrs.Delete()
		err = attrs.Update(windows.PROC_THREAD_ATTRIBUTE_HANDLE_LIST, unsafe.Pointer(&own[0]), uintptr(len(own))*unsafe.Sizeof(own[0]))
	}
	if err != nil {
		closeChildEnds()
		closeParentEnds()
		return nil, fmt.Errorf("список дескрипторів: %w", err)
	}
	si := windows.StartupInfoEx{ProcThreadAttributeList: attrs.List(), StartupInfo: windows.StartupInfo{
		Cb:        uint32(unsafe.Sizeof(windows.StartupInfoEx{})),
		Flags:     windows.STARTF_USESTDHANDLES,
		StdInput:  stdinR,
		StdOutput: stdoutW,
		StdErr:    stderrW,
	}}
	var pi windows.ProcessInformation
	flags := uint32(windows.CREATE_SUSPENDED | windows.CREATE_UNICODE_ENVIRONMENT | windows.CREATE_NO_WINDOW | windows.EXTENDED_STARTUPINFO_PRESENT)

	err = windows.CreateProcess(appPtr, cmdLinePtr, nil, nil, true, flags, &envBlock[0], dirPtr, &si.StartupInfo, &pi)
	// Close child-side pipe handles in the parent immediately after CreateProcess,
	// regardless of success or failure, so stdout/stderr readers see EOF when children die.
	closeChildEnds()
	if err != nil {
		closeParentEnds()
		return nil, fmt.Errorf("CreateProcess(%s): %w", resolvedExe, err)
	}

	job, jobErr := attachToKillOnCloseJob(pi.Process)
	if jobErr != nil {
		_ = windows.TerminateProcess(pi.Process, 1)
		_ = windows.CloseHandle(pi.Thread)
		_ = windows.CloseHandle(pi.Process)
		closeParentEnds()
		return nil, jobErr
	}

	if _, err := windows.ResumeThread(pi.Thread); err != nil {
		_ = windows.TerminateJobObject(job, 1)
		_ = windows.CloseHandle(job)
		_ = windows.CloseHandle(pi.Thread)
		_ = windows.CloseHandle(pi.Process)
		closeParentEnds()
		return nil, fmt.Errorf("ResumeThread: %w", err)
	}
	_ = windows.CloseHandle(pi.Thread)

	return &managedProc{
		stdin:      os.NewFile(uintptr(stdinW), "stdin"),
		stdout:     os.NewFile(uintptr(stdoutR), "stdout"),
		stderr:     os.NewFile(uintptr(stderrR), "stderr"),
		procHandle: pi.Process,
		jobHandle:  job,
	}, nil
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

func (p *managedProc) Stdin() io.WriteCloser { return p.stdin }
func (p *managedProc) Stdout() io.ReadCloser { return p.stdout }
func (p *managedProc) Stderr() io.ReadCloser { return p.stderr }

func (p *managedProc) KillTree() error {
	p.killMu.Lock()
	defer p.killMu.Unlock()
	if p.killed || p.jobHandle == 0 {
		return nil
	}
	p.killed = true
	return windows.TerminateJobObject(p.jobHandle, 1)
}

func (p *managedProc) Wait() (int, error) {
	p.killMu.Lock()
	h := p.procHandle
	p.killMu.Unlock()
	if h == 0 {
		return -1, fmt.Errorf("процес уже закрито")
	}

	ev, err := windows.WaitForSingleObject(h, windows.INFINITE)
	var exitCode uint32
	var waitErr error
	if err != nil {
		waitErr = err
	} else if ev != windows.WAIT_OBJECT_0 {
		waitErr = fmt.Errorf("WaitForSingleObject повернув %d", ev)
	} else {
		waitErr = windows.GetExitCodeProcess(h, &exitCode)
	}

	p.killMu.Lock()
	p.waited = true
	if p.procHandle != 0 {
		_ = windows.CloseHandle(p.procHandle)
		p.procHandle = 0
	}
	if p.jobHandle != 0 {
		_ = windows.CloseHandle(p.jobHandle)
		p.jobHandle = 0
	}
	p.killMu.Unlock()

	return int(exitCode), waitErr
}

func buildCommandLine(argv []string) string {
	escaped := make([]string, len(argv))
	for i, arg := range argv {
		escaped[i] = syscall.EscapeArg(arg)
	}
	return strings.Join(escaped, " ")
}

func createUnicodeEnvBlock(env []string) []uint16 {
	if len(env) == 0 {
		env = os.Environ()
	}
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
