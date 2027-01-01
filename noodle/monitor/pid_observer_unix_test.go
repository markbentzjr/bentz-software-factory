//go:build !windows

package monitor

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/poteto/noodle/internal/procx"
)

func TestForceKillSessionByPIDStopsGroupAfterLeaderExits(t *testing.T) {
	runtimeDir := t.TempDir()
	sessionID := "cook-orphan"
	sessionDir := filepath.Join(runtimeDir, "sessions", sessionID)
	if err := os.MkdirAll(sessionDir, 0o755); err != nil {
		t.Fatalf("create session directory: %v", err)
	}
	workDir := t.TempDir()
	childPIDPath := filepath.Join(workDir, "child.pid")

	cmd := exec.Command("sh", "-c", "sleep 60 & echo $! > child.pid; exit 0")
	cmd.Dir = workDir
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		t.Fatalf("start process group: %v", err)
	}
	rootPID := cmd.Process.Pid
	defer func() {
		_ = syscall.Kill(-rootPID, syscall.SIGKILL)
	}()
	processJSON, err := json.Marshal(map[string]int{"pid": rootPID})
	if err != nil {
		t.Fatalf("marshal process metadata: %v", err)
	}
	if err := os.WriteFile(filepath.Join(sessionDir, "process.json"), processJSON, 0o644); err != nil {
		t.Fatalf("write process metadata: %v", err)
	}
	if err := cmd.Wait(); err != nil {
		t.Fatalf("wait for group leader: %v", err)
	}
	if procx.IsPIDAlive(rootPID) {
		t.Fatalf("group leader %d is still alive", rootPID)
	}
	childPIDData, err := os.ReadFile(childPIDPath)
	if err != nil {
		t.Fatalf("read child PID: %v", err)
	}
	childPID, err := strconv.Atoi(strings.TrimSpace(string(childPIDData)))
	if err != nil {
		t.Fatalf("parse child PID: %v", err)
	}
	if !procx.IsPIDAlive(childPID) {
		t.Fatalf("child process %d did not survive its leader", childPID)
	}

	forceKillSessionByPID(runtimeDir, sessionID)
	if err := waitForProcessGroupExit(rootPID); err != nil {
		t.Fatal(err)
	}
}

func waitForProcessGroupExit(pgid int) error {
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		err := syscall.Kill(-pgid, 0)
		if errors.Is(err, syscall.ESRCH) {
			return nil
		}
		if err != nil && !errors.Is(err, syscall.EPERM) {
			return err
		}
		time.Sleep(10 * time.Millisecond)
	}
	return errors.New("process group did not exit")
}
