package loop

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/poteto/noodle/config"
	loopruntime "github.com/poteto/noodle/runtime"
)

func newBacklogDoneTestLoop(t *testing.T, ar *fakeAdapterRunner) (*Loop, string) {
	t.Helper()
	projectDir := t.TempDir()
	runtimeDir := filepath.Join(projectDir, ".noodle")
	if err := os.MkdirAll(runtimeDir, 0o755); err != nil {
		t.Fatalf("mkdir runtime: %v", err)
	}
	l := New(projectDir, "noodle", config.DefaultConfig(), Dependencies{
		Runtimes: map[string]loopruntime.Runtime{"process": newMockRuntime()},
		Worktree: &fakeWorktree{},
		Adapter:  ar,
		Mise:     &fakeMise{},
		Monitor:  fakeMonitor{},
		Registry: testLoopRegistry(),
		Now:      time.Now,
	})
	return l, runtimeDir
}

func TestRunBacklogDoneQueuesRetryOnFailure(t *testing.T) {
	ar := &fakeAdapterRunner{doneFailRemaining: 1}
	l, runtimeDir := newBacklogDoneTestLoop(t, ar)

	if err := l.runBacklogDone(context.Background(), "order-1"); err != nil {
		t.Fatalf("runBacklogDone must not fail the completion path, got %v", err)
	}
	if len(l.pendingBacklogDone) != 1 {
		t.Fatalf("pending backlog done = %d, want 1", len(l.pendingBacklogDone))
	}
	if _, err := os.Stat(filepath.Join(runtimeDir, "backlog-done-pending.json")); err != nil {
		t.Fatalf("pending file not persisted: %v", err)
	}

	if err := l.retryPendingBacklogDone(context.Background()); err != nil {
		t.Fatalf("retryPendingBacklogDone: %v", err)
	}
	if len(l.pendingBacklogDone) != 0 {
		t.Fatalf("pending backlog done = %d after retry, want 0", len(l.pendingBacklogDone))
	}
	if len(ar.doneCalls) != 2 || ar.doneCalls[0] != "order-1" || ar.doneCalls[1] != "order-1" {
		t.Fatalf("done calls = %#v, want two attempts for order-1", ar.doneCalls)
	}
}

func TestRunBacklogDoneMissingAdapterIsNoop(t *testing.T) {
	ar := &fakeAdapterRunner{
		doneFailRemaining: 5,
		doneErr:           errors.New("backlog adapter not configured"),
	}
	l, _ := newBacklogDoneTestLoop(t, ar)

	if err := l.runBacklogDone(context.Background(), "order-1"); err != nil {
		t.Fatalf("runBacklogDone: %v", err)
	}
	if len(l.pendingBacklogDone) != 0 {
		t.Fatal("missing adapter must not queue a retry")
	}
}

func TestPendingBacklogDoneReloadedAcrossRestarts(t *testing.T) {
	ar := &fakeAdapterRunner{doneFailRemaining: 1}
	l1, runtimeDir := newBacklogDoneTestLoop(t, ar)
	if err := l1.runBacklogDone(context.Background(), "order-7"); err != nil {
		t.Fatalf("runBacklogDone: %v", err)
	}
	pendingPath := filepath.Join(runtimeDir, "backlog-done-pending.json")
	if _, err := os.Stat(pendingPath); err != nil {
		t.Fatalf("pending file missing: %v", err)
	}

	ar2 := &fakeAdapterRunner{}
	l2, _ := newBacklogDoneTestLoop(t, ar2)
	// Point the second loop at the same runtimeDir.
	l2.runtimeDir = runtimeDir
	if err := l2.retryPendingBacklogDone(context.Background()); err != nil {
		t.Fatalf("retry after restart: %v", err)
	}
	if len(ar2.doneCalls) != 1 || ar2.doneCalls[0] != "order-7" {
		t.Fatalf("restart retry calls = %#v, want one for order-7", ar2.doneCalls)
	}
	if len(l2.pendingBacklogDone) != 0 {
		t.Fatal("pending set must be empty after successful retry")
	}
}
