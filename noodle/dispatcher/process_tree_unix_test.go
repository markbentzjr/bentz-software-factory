//go:build !windows

package dispatcher

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/poteto/noodle/internal/procx"
)

func TestProcessHandleExitReleasesDescendantWorktreeUnix(t *testing.T) {
	root := t.TempDir()
	worktree := filepath.Join(root, "worktree")
	if err := os.Mkdir(worktree, 0o755); err != nil {
		t.Fatalf("create worktree: %v", err)
	}
	pidFile := filepath.Join(root, "child.pid")

	cmd := exec.Command("sh", "-c", `sleep 60 & echo $! > "$1"`, "sh", pidFile)
	cmd.Dir = worktree
	handle, err := StartProcess(cmd)
	if err != nil {
		t.Fatalf("start process: %v", err)
	}

	select {
	case <-handle.Done():
	case <-time.After(10 * time.Second):
		t.Fatal("process did not exit")
	}

	data, err := os.ReadFile(pidFile)
	if err != nil {
		t.Fatalf("read child PID: %v", err)
	}
	childPID, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil {
		t.Fatalf("parse child PID: %v", err)
	}
	if procx.IsPIDAlive(childPID) {
		t.Fatalf("child process %d survived its session", childPID)
	}
}
