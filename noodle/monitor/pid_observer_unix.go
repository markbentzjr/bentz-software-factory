//go:build !windows

package monitor

import (
	"path/filepath"

	"github.com/poteto/noodle/internal/procx"
)

func terminateSessionByPID(runtimeDir, sessionID string) {
	if pid := sessionPID(runtimeDir, sessionID); pid > 0 {
		_ = procx.TerminateProcessTree(pid)
	}
}

func forceKillSessionByPID(runtimeDir, sessionID string) {
	if pid := sessionPID(runtimeDir, sessionID); pid > 0 {
		_ = procx.ForceKillProcessTree(pid)
	}
}

func sessionPID(runtimeDir, sessionID string) int {
	pidPath := filepath.Join(runtimeDir, "sessions", sessionID, "process.json")
	pid, err := procx.ReadPIDFile(pidPath)
	if err != nil {
		return 0
	}
	return pid
}
