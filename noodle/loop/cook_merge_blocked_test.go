package loop

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/poteto/noodle/config"
	"github.com/poteto/noodle/internal/state"
	loopruntime "github.com/poteto/noodle/runtime"
	"github.com/poteto/noodle/worktree"
)

// A merge refused because the root checkout is dirty must retain the completed
// worktree and branch, keep the stage in merging state, and retry the merge
// automatically once the root is clean.
func TestDirtyRootMergeIsRetainedAndRetried(t *testing.T) {
	projectDir := t.TempDir()
	runtimeDir := filepath.Join(projectDir, ".noodle")
	if err := os.MkdirAll(runtimeDir, 0o755); err != nil {
		t.Fatalf("mkdir runtime: %v", err)
	}
	ordersPath := writeTestOrders(t, runtimeDir, OrdersFile{
		Orders: []Order{testOrder("42", "execute", "execute", "claude", "claude-opus-4-6")},
	})

	runtime := newMockRuntime()
	wt := &fakeWorktree{
		mergeErr: &worktree.RootDirtyError{Status: "?? scratch.txt"},
	}
	cfg := config.DefaultConfig()
	cfg.Mode = "auto"
	l := New(projectDir, "noodle", cfg, Dependencies{
		Runtimes: map[string]loopruntime.Runtime{"process": runtime},
		Worktree: wt,
		Adapter:  &fakeAdapterRunner{},
		Mise:     &fakeMise{},
		Monitor:  fakeMonitor{},
		Registry: testLoopRegistry(),
		Now:      time.Now,
	})

	if err := l.Cycle(context.Background()); err != nil {
		t.Fatalf("dispatch cycle: %v", err)
	}
	if len(runtime.sessions) != 1 {
		t.Fatalf("sessions = %d, want 1", len(runtime.sessions))
	}
	runtime.sessions[0].complete("completed")

	if err := l.Cycle(context.Background()); err != nil {
		t.Fatalf("blocked-merge cycle: %v", err)
	}

	if len(wt.merged) == 0 {
		t.Fatal("merge was never attempted")
	}
	if len(wt.cleaned) != 0 {
		t.Fatalf("blocked merge cleaned worktrees: %#v", wt.cleaned)
	}
	if len(l.cooks.blockedMerges) != 1 {
		t.Fatalf("blocked merges = %d, want 1 parked cook", len(l.cooks.blockedMerges))
	}
	canonicalOrder, ok := l.canonical.Orders["42"]
	if !ok {
		t.Fatal("canonical order 42 missing")
	}
	if canonicalOrder.Stages[0].Status != state.StageMerging {
		t.Fatalf("canonical stage status = %q, want merging", canonicalOrder.Stages[0].Status)
	}
	if canonicalOrder.Stages[0].Merge == nil || canonicalOrder.Stages[0].Merge.WorktreeName == "" {
		t.Fatal("canonical stage lost merge recovery metadata")
	}

	updated, err := readOrders(ordersPath)
	if err != nil {
		t.Fatalf("read orders after blocked merge: %v", err)
	}
	var blockedOrder *Order
	for i := range updated.Orders {
		if updated.Orders[i].ID == "42" {
			blockedOrder = &updated.Orders[i]
		}
	}
	if blockedOrder == nil || blockedOrder.Status == OrderStatusFailed {
		t.Fatalf("order after blocked merge = %#v, want retained non-failed order", blockedOrder)
	}

	// Simulate the user cleaning the root checkout; the next cycle must merge.
	attemptsBefore := len(wt.merged)
	wt.mergeErr = nil
	if err := l.Cycle(context.Background()); err != nil {
		t.Fatalf("retry cycle: %v", err)
	}
	if len(wt.merged) <= attemptsBefore {
		t.Fatalf("blocked merge was not retried (attempts = %d)", len(wt.merged))
	}
	if len(wt.cleaned) != 0 {
		t.Fatalf("retry cleaned worktrees: %#v", wt.cleaned)
	}
	if len(l.cooks.blockedMerges) != 0 {
		t.Fatal("blocked merge still parked after successful retry")
	}
	if got := l.canonical.Orders["42"].Stages[0].Status; got != state.StageCompleted {
		t.Fatalf("canonical stage status after retry = %q, want completed", got)
	}
	if got := l.canonical.Orders["42"].Status; got != state.OrderCompleted {
		t.Fatalf("canonical order status after retry = %q, want completed", got)
	}
}

// While the root stays dirty the merge keeps retrying and the worktree is
// never cleaned or the stage failed.
func TestDirtyRootMergeStaysParkedWhileRootDirty(t *testing.T) {
	projectDir := t.TempDir()
	runtimeDir := filepath.Join(projectDir, ".noodle")
	if err := os.MkdirAll(runtimeDir, 0o755); err != nil {
		t.Fatalf("mkdir runtime: %v", err)
	}
	ordersPath := writeTestOrders(t, runtimeDir, OrdersFile{
		Orders: []Order{testOrder("42", "execute", "execute", "claude", "claude-opus-4-6")},
	})

	runtime := newMockRuntime()
	wt := &fakeWorktree{
		mergeErr: &worktree.RootDirtyError{Status: "?? scratch.txt"},
	}
	cfg := config.DefaultConfig()
	cfg.Mode = "auto"
	l := New(projectDir, "noodle", cfg, Dependencies{
		Runtimes: map[string]loopruntime.Runtime{"process": runtime},
		Worktree: wt,
		Adapter:  &fakeAdapterRunner{},
		Mise:     &fakeMise{},
		Monitor:  fakeMonitor{},
		Registry: testLoopRegistry(),
		Now:      time.Now,
	})

	if err := l.Cycle(context.Background()); err != nil {
		t.Fatalf("dispatch cycle: %v", err)
	}
	runtime.sessions[0].complete("completed")
	if err := l.Cycle(context.Background()); err != nil {
		t.Fatalf("first blocked cycle: %v", err)
	}
	attempts := len(wt.merged)

	if err := l.Cycle(context.Background()); err != nil {
		t.Fatalf("second blocked cycle: %v", err)
	}
	if len(wt.merged) <= attempts {
		t.Fatalf("blocked merge not retried on next cycle (attempts = %d)", len(wt.merged))
	}
	if len(wt.cleaned) != 0 {
		t.Fatalf("blocked merge cleaned worktrees: %#v", wt.cleaned)
	}
	if len(l.cooks.blockedMerges) != 1 {
		t.Fatalf("blocked merges = %d, want 1", len(l.cooks.blockedMerges))
	}
	if got := l.canonical.Orders["42"].Stages[0].Status; got != state.StageMerging {
		t.Fatalf("canonical stage status = %q, want merging while blocked", got)
	}

	updated, err := readOrders(ordersPath)
	if err != nil {
		t.Fatalf("read orders: %v", err)
	}
	for _, order := range updated.Orders {
		if order.ID == "42" && order.Status == OrderStatusFailed {
			t.Fatal("order failed while merge was only blocked")
		}
	}
}
