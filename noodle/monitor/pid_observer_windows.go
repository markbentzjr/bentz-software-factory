//go:build windows

package monitor

import (
	"path/filepath"

	"github.com/poteto/noodle/internal/procx"
)

func terminateSessionByPID(runtimeDir, sessionID string) {
	pid, ok := sessionPID(runtimeDir, sessionID)
	if !ok {
		return
	}
	_ = procx.TerminateProcessTree(pid)
}

func forceKillSessionByPID(runtimeDir, sessionID string) {
	pid, ok := sessionPID(runtimeDir, sessionID)
	if !ok {
		return
	}
	_ = procx.ForceKillProcessTree(pid)
}

func sessionPID(runtimeDir, sessionID string) (int, bool) {
	pidPath := filepath.Join(runtimeDir, "sessions", sessionID, "process.json")
	pid, err := procx.ReadPIDFile(pidPath)
	if err != nil || !procx.IsPIDAlive(pid) {
		return 0, false
	}
	return pid, true
}
