package loop

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/poteto/noodle/adapter"
	"github.com/poteto/noodle/config"
	"github.com/poteto/noodle/internal/state"
	"github.com/poteto/noodle/mise"
	loopruntime "github.com/poteto/noodle/runtime"
)

func newPruneTestLoop(t *testing.T, wt *fakeWorktree) *Loop {
	t.Helper()
	projectDir := t.TempDir()
	runtimeDir := filepath.Join(projectDir, ".noodle")
	if err := os.MkdirAll(runtimeDir, 0o755); err != nil {
		t.Fatalf("mkdir runtime: %v", err)
	}
	return New(projectDir, "noodle", config.DefaultConfig(), Dependencies{
		Runtimes: map[string]loopruntime.Runtime{"process": newMockRuntime()},
		Worktree: wt,
		Adapter:  &fakeAdapterRunner{},
		Mise:     &fakeMise{},
		Monitor:  fakeMonitor{},
		Registry: testLoopRegistry(),
		Now:      time.Now,
	})
}

func TestProtectedWorktreeNamesCoversLiveOwners(t *testing.T) {
	wt := &fakeWorktree{}
	l := newPruneTestLoop(t, wt)

	l.cooks.activeCooksByOrder["order-a"] = &cookHandle{worktreeName: "order-a-0-execute"}
	l.cooks.pendingReview["order-b"] = &pendingReviewCook{worktreeName: "order-b-1-quality"}
	l.canonical.Orders["order-c"] = state.OrderNode{
		Status: state.OrderActive,
		Stages: []state.StageNode{
			{
				StageIndex: 0,
				TaskKey:    "factory-issue",
				Status:     state.StageMerging,
				Merge:      &state.MergeRecoveryNode{WorktreeName: "order-c-0-factory-issue"},
			},
		},
	}
	l.canonical.Orders["order-done"] = state.OrderNode{
		Status: state.OrderCompleted,
		Stages: []state.StageNode{
			{StageIndex: 0, TaskKey: "execute", Status: state.StageCompleted},
		},
	}

	protected := l.protectedWorktreeNames()
	for _, name := range []string{
		"order-a-0-execute",
		"order-b-1-quality",
		"order-c-0-factory-issue",
	} {
		if !protected[name] {
			t.Fatalf("protected worktree %q missing from set", name)
		}
	}
	if protected["order-done-0-execute"] {
		t.Fatal("terminal order's worktree must not be protected")
	}
}

func TestPruneStaleWorktreesPassesProtectionToWorktree(t *testing.T) {
	wt := &fakeWorktree{}
	l := newPruneTestLoop(t, wt)
	l.cooks.activeCooksByOrder["order-a"] = &cookHandle{worktreeName: "order-a-0-execute"}

	l.pruneStaleWorktrees()

	if wt.pruneExceptCalls != 1 {
		t.Fatalf("PruneExcept calls = %d, want 1", wt.pruneExceptCalls)
	}
	if !wt.pruneProtected[0]["order-a-0-execute"] {
		t.Fatal("active cook worktree not passed as protected")
	}
}

func TestPruneStaleWorktreesWarnsNotFatal(t *testing.T) {
	wt := &fakeWorktree{pruneErr: errFakePrune{}}
	l := newPruneTestLoop(t, wt)

	l.pruneStaleWorktrees() // must not panic or return an error
	if wt.pruneExceptCalls != 1 {
		t.Fatalf("PruneExcept calls = %d, want 1", wt.pruneExceptCalls)
	}
}

type errFakePrune struct{}

func (errFakePrune) Error() string { return "prune failed" }

func TestDrainMergeResultsPrunesAfterSuccessfulMerge(t *testing.T) {
	projectDir := t.TempDir()
	runtimeDir := filepath.Join(projectDir, ".noodle")
	if err := os.MkdirAll(runtimeDir, 0o755); err != nil {
		t.Fatalf("mkdir runtime: %v", err)
	}
	orders := OrdersFile{Orders: []Order{testOrder("42", "execute", "execute", "claude", "claude-opus-4-6")}}
	ordersPath := filepath.Join(runtimeDir, "orders.json")
	if err := writeOrdersAtomic(ordersPath, orders); err != nil {
		t.Fatalf("write orders: %v", err)
	}

	cfg := config.DefaultConfig()
	cfg.Mode = "auto"
	rt := newMockRuntime()
	wt := &fakeWorktree{}
	l := New(projectDir, "noodle", cfg, Dependencies{
		Runtimes:   map[string]loopruntime.Runtime{"process": rt},
		Worktree:   wt,
		Adapter:    &fakeAdapterRunner{},
		Mise:       &fakeMise{brief: mise.Brief{Backlog: []adapter.BacklogItem{{ID: "1", Title: "test", Status: "open"}}}},
		Monitor:    fakeMonitor{},
		Registry:   testLoopRegistry(),
		Now:        time.Now,
		OrdersFile: ordersPath,
	})
	if err := l.Cycle(context.Background()); err != nil {
		t.Fatalf("spawn cycle: %v", err)
	}
	if len(rt.sessions) != 1 {
		t.Fatalf("sessions = %d", len(rt.sessions))
	}
	rt.sessions[0].complete("completed")
	if err := l.Cycle(context.Background()); err != nil {
		t.Fatalf("completion cycle: %v", err)
	}
	if len(wt.merged) != 1 {
		t.Fatalf("merges = %d, want 1", len(wt.merged))
	}
	if wt.pruneExceptCalls == 0 {
		t.Fatal("expected automatic prune after successful merge")
	}
}
