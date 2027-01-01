//go:build windows

package procx

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

const (
	processStillActive  = 259
	windowsAccessDenied = 5
)

// IsPIDAlive checks process liveness via OpenProcess/GetExitCodeProcess.
// Access denied means the process exists but is owned by another user/system.
func IsPIDAlive(pid int) bool {
	if pid <= 0 {
		return false
	}

	handle, err := syscall.OpenProcess(syscall.PROCESS_QUERY_INFORMATION, false, uint32(pid))
	if err != nil {
		errno, ok := err.(syscall.Errno)
		return ok && errno == windowsAccessDenied
	}
	defer syscall.CloseHandle(handle)

	var exitCode uint32
	if err := syscall.GetExitCodeProcess(handle, &exitCode); err != nil {
		return false
	}
	return exitCode == processStillActive
}

func TerminateProcessTree(pid int) error {
	return taskkillProcessTree(pid, false)
}

func ForceKillProcessTree(pid int) error {
	return taskkillProcessTree(pid, true)
}

func taskkillProcessTree(pid int, force bool) error {
	if pid <= 0 || !IsPIDAlive(pid) {
		return nil
	}

	executable := "taskkill.exe"
	if systemRoot := strings.TrimSpace(os.Getenv("SystemRoot")); systemRoot != "" {
		executable = filepath.Join(systemRoot, "System32", executable)
	}
	args := []string{"/PID", strconv.Itoa(pid), "/T"}
	if force {
		args = append(args, "/F")
	}
	output, err := exec.Command(executable, args...).CombinedOutput()
	if err == nil || !IsPIDAlive(pid) {
		return nil
	}
	return fmt.Errorf("taskkill process tree %d: %w: %s", pid, err, strings.TrimSpace(string(output)))
}
