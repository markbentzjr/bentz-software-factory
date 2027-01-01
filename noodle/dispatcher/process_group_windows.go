//go:build windows

package dispatcher

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var ntResumeProcess = windows.NewLazySystemDLL("ntdll.dll").NewProc("NtResumeProcess")

func configureChildProcess(cmd *exec.Cmd) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.CreationFlags |= windows.CREATE_SUSPENDED
}

func attachChildProcessTree(cmd *exec.Cmd) (processTree, error) {
	if cmd.Process == nil {
		return nil, fmt.Errorf("child process is not started")
	}

	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return nil, fmt.Errorf("create job object: %w", err)
	}
	jobOpen := true
	defer func() {
		if jobOpen {
			_ = windows.CloseHandle(job)
		}
	}()

	limits := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{}
	limits.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	if _, err := windows.SetInformationJobObject(
		job,
		windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&limits)),
		uint32(unsafe.Sizeof(limits)),
	); err != nil {
		return nil, fmt.Errorf("set job object limits: %w", err)
	}

	process, err := windows.OpenProcess(
		windows.PROCESS_QUERY_LIMITED_INFORMATION|windows.PROCESS_SET_QUOTA|windows.PROCESS_SUSPEND_RESUME|windows.PROCESS_TERMINATE,
		false,
		uint32(cmd.Process.Pid),
	)
	if err != nil {
		return nil, fmt.Errorf("open suspended child process: %w", err)
	}
	defer windows.CloseHandle(process)

	if err := windows.AssignProcessToJobObject(job, process); err != nil {
		return nil, fmt.Errorf("assign child process to job object: %w", err)
	}
	if err := ntResumeProcess.Find(); err != nil {
		return nil, fmt.Errorf("find process resume API: %w", err)
	}
	status, _, _ := ntResumeProcess.Call(uintptr(process))
	if status != 0 {
		return nil, fmt.Errorf("resume child process: NTSTATUS 0x%x", status)
	}

	jobOpen = false
	return &windowsProcessTree{job: job}, nil
}

type windowsProcessTree struct {
	mu     sync.Mutex
	job    windows.Handle
	closed bool
}

func (t *windowsProcessTree) ForceKill() error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.closed {
		return nil
	}
	return t.terminateAndWait()
}

func (t *windowsProcessTree) Close() error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.closed {
		return nil
	}
	t.closed = true
	terminateErr := t.terminateAndWait()
	closeErr := windows.CloseHandle(t.job)
	if terminateErr != nil {
		return terminateErr
	}
	return closeErr
}

func (t *windowsProcessTree) terminateAndWait() error {
	_ = windows.TerminateJobObject(t.job, 1)
	result, err := windows.WaitForSingleObject(t.job, 5000)
	if err != nil {
		return fmt.Errorf("wait for child process tree: %w", err)
	}
	if result != windows.WAIT_OBJECT_0 {
		return fmt.Errorf("child process tree did not exit before timeout")
	}
	return nil
}

func terminateProcess(cmd *exec.Cmd) error {
	if cmd.Process == nil {
		return nil
	}
	err := cmd.Process.Signal(os.Interrupt)
	if err == nil || errors.Is(err, os.ErrProcessDone) {
		return nil
	}
	return cmd.Process.Kill()
}

func forceKillProcess(cmd *exec.Cmd) error {
	if cmd.Process == nil {
		return nil
	}
	err := cmd.Process.Kill()
	if errors.Is(err, os.ErrProcessDone) {
		return nil
	}
	return err
}
