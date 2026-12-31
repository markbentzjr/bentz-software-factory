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
	if got := queuedSchedule.Stages[0].Status; got != StageStatusPending {
		t.Fatalf("scheduler stage status = %q, want pending", got)
	}
	if !strings.Contains(queuedSchedule.Rationale, "root checkout has uncommitted changes") {
		t.Fatalf("scheduler rationale omits merge failure: %q", queuedSchedule.Rationale)
	}
	if !strings.Contains(queuedSchedule.Rationale, "Do not commit, stash, reset, or overwrite") {
		t.Fatalf("scheduler rationale omits root-change safety guidance: %q", queuedSchedule.Rationale)
	}
	if len(l.reconciledFailures) != 1 || l.reconciledFailures[0].OrderID != "42" {
		t.Fatalf("scheduler failure context = %#v, want order 42", l.reconciledFailures)
	}
}
