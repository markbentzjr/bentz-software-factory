//go:build windows

package dispatcher

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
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
	child.Env = processTreeTestEnv("child", worktree, "", os.Getenv(processTreeReady))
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
	cmd.Env = processTreeTestEnv(role, worktree, pidFile, readyFile)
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
		if process, err := os.FindProcess(childPID); err == nil {
			_ = process.Kill()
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

func TestProcessTreeOwnerExitReleasesDescendantWorktree(t *testing.T) {
	root := t.TempDir()
	worktree := filepath.Join(root, "worktree")
	if err := os.Mkdir(worktree, 0o755); err != nil {
		t.Fatalf("create worktree: %v", err)
	}
	pidFile := filepath.Join(root, "child.pid")
	readyFile := filepath.Join(root, "child.ready")

	owner := exec.Command(os.Args[0], "-test.run=^TestProcessTreeOwnerHelper$")
	owner.Dir = worktree
	owner.Env = processTreeTestEnv("owner", worktree, pidFile, readyFile)
	if err := owner.Start(); err != nil {
		t.Fatalf("start process owner: %v", err)
	}

	childPID, err := waitForProcessTreePID(pidFile)
	if err != nil {
		_ = owner.Process.Kill()
		_ = owner.Wait()
		t.Fatal(err)
	}
	agentPID, err := waitForProcessTreePID(pidFile + ".agent")
	if err != nil {
		_ = owner.Process.Kill()
		_ = owner.Wait()
		t.Fatal(err)
	}
	defer func() {
		for _, pid := range []int{childPID, agentPID} {
			process, err := os.FindProcess(pid)
			if err == nil {
				_ = process.Kill()
			}
		}
	}()
	if err := waitForProcessTreeFile(readyFile); err != nil {
		_ = owner.Process.Kill()
		_ = owner.Wait()
		t.Fatal(err)
	}
	if err := owner.Wait(); err != nil {
		t.Fatalf("wait for process owner: %v", err)
	}
	if err := waitForProcessTreeExit(agentPID); err != nil {
		t.Fatal(err)
	}
	if err := waitForProcessTreeExit(childPID); err != nil {
		t.Fatal(err)
	}
	if err := renameProcessTreeWorktree(worktree, worktree+".quarantine"); err != nil {
		t.Fatalf("worktree remained locked after owner exit: %v", err)
	}
}

func TestProcessTreeOwnerHelper(t *testing.T) {
	if os.Getenv(processTreeRoleEnv) != "owner" {
		return
	}
	worktree := os.Getenv(processTreeDirEnv)
	cmd := exec.Command(os.Args[0], "-test.run=^TestProcessTreeHelper$")
	cmd.Dir = worktree
	cmd.Env = processTreeTestEnv(
		"wait",
		worktree,
		os.Getenv(processTreePIDEnv),
		os.Getenv(processTreeReady),
	)
	handle, err := StartProcess(cmd)
	if err != nil {
		os.Exit(1)
	}
	if err := os.WriteFile(os.Getenv(processTreePIDEnv)+".agent", []byte(strconv.Itoa(handle.PID())), 0o644); err != nil {
		os.Exit(4)
	}
	if _, err := waitForProcessTreePID(os.Getenv(processTreePIDEnv)); err != nil {
		os.Exit(2)
	}
	if err := waitForProcessTreeFile(os.Getenv(processTreeReady)); err != nil {
		os.Exit(3)
	}
	_ = handle
	os.Exit(0)
}

func waitForProcessTreePID(path string) (int, error) {
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		data, err := os.ReadFile(path)
		if err == nil && len(data) > 0 {
			pid, parseErr := strconv.Atoi(string(data))
			if parseErr == nil {
				return pid, nil
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	return 0, fmt.Errorf("child PID file %s was not written", path)
}

func waitForProcessTreeExit(pid int) error {
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if !procx.IsPIDAlive(pid) {
			return nil
		}
		time.Sleep(10 * time.Millisecond)
	}
	return fmt.Errorf("child process %d survived process owner exit", pid)
}

func renameProcessTreeWorktree(source, destination string) error {
	deadline := time.Now().Add(3 * time.Second)
	var err error
	for time.Now().Before(deadline) {
		if err = os.Rename(source, destination); err == nil {
			return nil
		}
		time.Sleep(20 * time.Millisecond)
	}
	return err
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

func processTreeTestEnv(role, worktree, pidFile, readyFile string) []string {
	values := []struct {
		key   string
		value string
	}{
		{processTreeRoleEnv, role},
		{processTreeDirEnv, worktree},
		{processTreePIDEnv, pidFile},
		{processTreeReady, readyFile},
	}
	env := make([]string, 0, len(os.Environ())+len(values))
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		replaced := false
		for _, value := range values {
			if strings.EqualFold(key, value.key) {
				replaced = true
				break
			}
		}
		if !replaced {
			env = append(env, entry)
		}
	}
	for _, value := range values {
		env = append(env, value.key+"="+value.value)
	}
	return env
}
