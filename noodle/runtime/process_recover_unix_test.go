//go:build !windows

package runtime

import (
	"context"
	"encoding/json"
	"fmt"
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

func TestProcessRuntimeRecoverStopsOrphanedProcessGroup(t *testing.T) {
	root := t.TempDir()
	runtimeDir := filepath.Join(root, ".noodle")
	sessionID := "cook-orphaned"
	sessionDir := filepath.Join(runtimeDir, "sessions", sessionID)
	if err := os.MkdirAll(sessionDir, 0o755); err != nil {
		t.Fatalf("create session directory: %v", err)
	}

	childPIDPath := filepath.Join(root, "child.pid")
	cmd := exec.Command("sh", "-c", `sleep 60 & echo $! > "$1"`, "sh", childPIDPath)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		t.Fatalf("start process group: %v", err)
	}
	rootPID := cmd.Process.Pid

	childPID, err := waitForOrphanProcessPID(childPIDPath)
	if err != nil {
		_ = procx.ForceKillProcessTree(rootPID)
		_ = cmd.Wait()
		t.Fatal(err)
	}
	defer func() { _ = procx.ForceKillProcessTree(rootPID) }()
	if err := cmd.Wait(); err != nil {
		t.Fatalf("wait for group leader: %v", err)
	}
	if !procx.IsPIDAlive(childPID) {
		t.Fatalf("child process %d exited before recovery", childPID)
	}

	processMeta, err := json.Marshal(map[string]any{
		"pid":        rootPID,
		"session_id": sessionID,
		"started_at": time.Now().UTC().Format(time.RFC3339),
	})
	if err != nil {
		t.Fatalf("encode process metadata: %v", err)
	}
	if err := os.WriteFile(filepath.Join(sessionDir, "process.json"), processMeta, 0o644); err != nil {
		t.Fatalf("write process metadata: %v", err)
	}
	if err := os.WriteFile(filepath.Join(sessionDir, "meta.json"), []byte(`{"session_id":"cook-orphaned","status":"running"}`), 0o644); err != nil {
		t.Fatalf("write session metadata: %v", err)
	}

	rt := &processRuntime{DispatcherRuntime: NewDispatcherRuntime("process", nil, runtimeDir)}
	recovered, err := rt.Recover(context.Background())
	if err != nil {
		t.Fatalf("recover orphaned session: %v", err)
	}
	if len(recovered) != 0 {
		t.Fatalf("recovered %d sessions, want 0", len(recovered))
	}
	if procx.IsPIDAlive(childPID) {
		t.Fatalf("orphaned child process %d survived startup recovery", childPID)
	}
}

func TestProcessRuntimeRecoverStopsRecordedProcessWithoutSessionMetadata(t *testing.T) {
	runtimeDir := filepath.Join(t.TempDir(), ".noodle")
	sessionID := "cook-without-meta"
	sessionDir := filepath.Join(runtimeDir, "sessions", sessionID)
	if err := os.MkdirAll(sessionDir, 0o755); err != nil {
		t.Fatalf("create session directory: %v", err)
	}

	childPIDPath := filepath.Join(t.TempDir(), "child.pid")
	cmd := exec.Command("sh", "-c", `sleep 60 & echo $! > "$1"; exit 0`, "sh", childPIDPath)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		t.Fatalf("start process group: %v", err)
	}
	rootPID := cmd.Process.Pid
	waited := false
	t.Cleanup(func() {
		if !waited {
			_ = procx.ForceKillProcessTree(rootPID)
			_ = cmd.Wait()
		}
	})

	childPID, err := waitForOrphanProcessPID(childPIDPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Wait(); err != nil {
		t.Fatalf("wait for group leader: %v", err)
	}
	waited = true
	if procx.IsPIDAlive(rootPID) {
		t.Fatalf("group leader %d is still alive", rootPID)
	}
	if !procx.IsPIDAlive(childPID) {
		t.Fatalf("child process %d exited before recovery", childPID)
	}
	processMeta, err := json.Marshal(map[string]any{
		"pid":        rootPID,
		"session_id": sessionID,
		"started_at": time.Now().UTC().Format(time.RFC3339),
	})
	if err != nil {
		t.Fatalf("encode process metadata: %v", err)
	}
	if err := os.WriteFile(filepath.Join(sessionDir, "process.json"), processMeta, 0o644); err != nil {
		t.Fatalf("write process metadata: %v", err)
	}

	rt := &processRuntime{DispatcherRuntime: NewDispatcherRuntime("process", nil, runtimeDir)}
	if _, err := rt.Recover(context.Background()); err != nil {
		t.Fatalf("recover incomplete session: %v", err)
	}
	if procx.IsPIDAlive(childPID) {
		t.Fatalf("child process %d survived recovery", childPID)
	}
}

func waitForOrphanProcessPID(path string) (int, error) {
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		data, err := os.ReadFile(path)
		if err == nil {
			pid, parseErr := strconv.Atoi(strings.TrimSpace(string(data)))
			if parseErr == nil {
				return pid, nil
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	return 0, fmt.Errorf("child PID file %s was not written", path)
}
