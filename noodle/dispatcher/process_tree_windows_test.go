//go:build windows

package dispatcher

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/poteto/noodle/internal/procx"
)

const (
	processTreeRoleEnv = "NOODLE_PROCESS_TREE_ROLE"
	processTreeDirEnv  = "NOODLE_PROCESS_TREE_DIR"
	processTreePIDEnv  = "NOODLE_PROCESS_TREE_PID_FILE"
	processTreeReady   = "NOODLE_PROCESS_TREE_READY_FILE"
)

func TestProcessTreeHelper(t *testing.T) {
	role := os.Getenv(processTreeRoleEnv)
	if role == "" {
		return
	}

	worktree := os.Getenv(processTreeDirEnv)
	if err := os.Chdir(worktree); err != nil {
		t.Fatalf("change to worktree: %v", err)
	}
	if role == "child" {
		if err := os.WriteFile(os.Getenv(processTreeReady), []byte("ready"), 0o644); err != nil {
			t.Fatalf("write child ready marker: %v", err)
		}
		for {
			time.Sleep(time.Minute)
		}
	}

	child := exec.Command(os.Args[0], "-test.run=^TestProcessTreeHelper$")
	child.Env = append(os.Environ(), processTreeRoleEnv+"=child")
	child.Dir = worktree
	child.Stdout = io.Discard
	child.Stderr = io.Discard
	if err := child.Start(); err != nil {
		t.Fatalf("start child process: %v", err)
	}
	if err := os.WriteFile(os.Getenv(processTreePIDEnv), []byte(strconv.Itoa(child.Process.Pid)), 0o644); err != nil {
		t.Fatalf("write child PID: %v", err)
	}
	if err := waitForProcessTreeFile(os.Getenv(processTreeReady)); err != nil {
		t.Fatal(err)
	}

	if role == "wait" {
		select {}
	}
}

func TestProcessHandleExitReleasesDescendantWorktree(t *testing.T) {
	assertProcessHandleReleasesDescendantWorktree(t, "exit")
}

func TestProcessHandleForceKillReleasesDescendantWorktree(t *testing.T) {
	assertProcessHandleReleasesDescendantWorktree(t, "wait")
}

func assertProcessHandleReleasesDescendantWorktree(t *testing.T, role string) {
	t.Helper()
	root := t.TempDir()
	worktree := filepath.Join(root, "worktree")
	if err := os.Mkdir(worktree, 0o755); err != nil {
		t.Fatalf("create worktree: %v", err)
	}
	pidFile := filepath.Join(root, "child.pid")
	readyFile := filepath.Join(root, "child.ready")

	cmd := exec.Command(os.Args[0], "-test.run=^TestProcessTreeHelper$")
	cmd.Dir = worktree
	cmd.Env = append(os.Environ(),
		processTreeRoleEnv+"="+role,
		processTreeDirEnv+"="+worktree,
		processTreePIDEnv+"="+pidFile,
		processTreeReady+"="+readyFile,
	)
	handle, err := StartProcess(cmd)
	if err != nil {
		t.Fatalf("start process: %v", err)
	}

	childPID, err := waitForProcessTreePID(pidFile)
	if err != nil {
		_ = handle.ForceKill()
		t.Fatal(err)
	}
	defer func() {
		if procx.IsPIDAlive(childPID) {
			if process, err := os.FindProcess(childPID); err == nil {
				_ = process.Kill()
			}
		}
	}()
	if err := waitForProcessTreeFile(readyFile); err != nil {
		_ = handle.ForceKill()
		t.Fatal(err)
	}

	if role == "wait" {
		if err := handle.ForceKill(); err != nil {
			t.Fatalf("force kill process tree: %v", err)
		}
	}
	select {
	case <-handle.Done():
	case <-time.After(10 * time.Second):
		t.Fatal("process did not exit")
	}

	if procx.IsPIDAlive(childPID) {
		t.Fatalf("child process %d survived its session", childPID)
	}
	if err := os.Rename(worktree, worktree+".quarantine"); err != nil {
		t.Fatalf("worktree remained locked after session exit: %v", err)
	}
}

func waitForProcessTreePID(path string) (int, error) {
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		data, err := os.ReadFile(path)
		if err == nil {
			pid, parseErr := strconv.Atoi(string(data))
			if parseErr != nil {
				return 0, fmt.Errorf("parse child PID: %w", parseErr)
			}
			return pid, nil
		}
		time.Sleep(10 * time.Millisecond)
	}
	return 0, fmt.Errorf("child PID file %s was not written", path)
}

func waitForProcessTreeFile(path string) error {
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(path); err == nil {
			return nil
		}
		time.Sleep(10 * time.Millisecond)
	}
	return fmt.Errorf("child ready file %s was not written", path)
}
