//go:build !windows

package dispatcher

import (
	"errors"
	"os/exec"
	"syscall"

	"github.com/poteto/noodle/internal/procx"
)

func configureChildProcess(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

func attachChildProcessTree(cmd *exec.Cmd) (processTree, error) {
	if cmd.Process == nil {
		return nil, errors.New("child process is not started")
	}
	return &unixProcessTree{pgid: cmd.Process.Pid}, nil
}

type unixProcessTree struct {
	pgid int
}

func (t *unixProcessTree) ForceKill() error {
	return procx.ForceKillProcessTree(t.pgid)
}

func (t *unixProcessTree) Close() error {
	return procx.ForceKillProcessTree(t.pgid)
}

func terminateProcess(cmd *exec.Cmd) error {
	return signalProcessGroup(cmd, syscall.SIGTERM)
}

func forceKillProcess(cmd *exec.Cmd) error {
	return signalProcessGroup(cmd, syscall.SIGKILL)
}

func signalProcessGroup(cmd *exec.Cmd, signal syscall.Signal) error {
	if cmd.Process == nil {
		return nil
	}
	pgid, err := syscall.Getpgid(cmd.Process.Pid)
	if err != nil {
		if errors.Is(err, syscall.ESRCH) {
			return nil
		}
		return err
	}
	err = syscall.Kill(-pgid, signal)
	if errors.Is(err, syscall.ESRCH) {
		return nil
	}
	return err
}
