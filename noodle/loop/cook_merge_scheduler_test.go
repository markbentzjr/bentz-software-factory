package loop

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/poteto/noodle/config"
	loopruntime "github.com/poteto/noodle/runtime"
)

func TestMergeFailureQueuesSchedulerWhenNoSchedulerIsActive(t *testing.T) {
	projectDir := t.TempDir()
	runtimeDir := filepath.Join(projectDir, ".noodle")
	if err := os.MkdirAll(runtimeDir, 0o755); err != nil {
		t.Fatalf("mkdir runtime: %v", err)
	}
	ordersPath := writeTestOrders(t, runtimeDir, OrdersFile{
		Orders: []Order{testOrder("42", "execute", "execute", "claude", "claude-opus-4-6")},
	})

	runtime := newMockRuntime()
	cfg := config.DefaultConfig()
	cfg.Mode = "auto"
	l := New(projectDir, "noodle", cfg, Dependencies{
		Runtimes: map[string]loopruntime.Runtime{"process": runtime},
		Worktree: &fakeWorktree{
			mergeErr: errors.New("merge 20-0-execute: root checkout has uncommitted changes"),
		},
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
		t.Fatalf("merge-failure cycle: %v", err)
	}

	updated, err := readOrders(ordersPath)
	if err != nil {
		t.Fatalf("read orders after merge failure: %v", err)
	}
	var failedOrder, queuedSchedule *Order
	for i := range updated.Orders {
		switch updated.Orders[i].ID {
		case "42":
			failedOrder = &updated.Orders[i]
		case scheduleOrderID:
			queuedSchedule = &updated.Orders[i]
		}
	}
	if failedOrder == nil || failedOrder.Status != OrderStatusFailed {
		t.Fatalf("failed order = %#v, want order 42 retained as failed", failedOrder)
	}
	if queuedSchedule == nil {
		t.Fatal("merge failure did not queue a scheduler order")
	}
	if got := queuedSchedule.Stages[0].Status; got != StageStatusActive {
		t.Fatalf("scheduler stage status = %q, want active", got)
	}
	if !strings.Contains(queuedSchedule.Rationale, "root checkout has uncommitted changes") {
		t.Fatalf("scheduler rationale omits merge failure: %q", queuedSchedule.Rationale)
	}
	if !strings.Contains(queuedSchedule.Rationale, "Never commit, stash, reset, or overwrite") {
		t.Fatalf("scheduler rationale omits root-change safety guidance: %q", queuedSchedule.Rationale)
	}
	runtime.mu.Lock()
	defer runtime.mu.Unlock()
	if len(runtime.calls) != 2 || runtime.calls[1].Skill != "schedule" {
		t.Fatalf("dispatch calls = %#v, want worker followed by scheduler", runtime.calls)
	}
	if !strings.Contains(runtime.calls[1].Prompt, "root checkout has uncommitted changes") {
		t.Fatalf("scheduler prompt omits merge failure: %q", runtime.calls[1].Prompt)
	}
	if !strings.Contains(runtime.calls[1].Prompt, "Never commit, stash, reset, or overwrite") {
		t.Fatalf("scheduler prompt omits root-change safety guidance: %q", runtime.calls[1].Prompt)
	}
}
