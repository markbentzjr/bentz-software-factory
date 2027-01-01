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

func TestCycleWorktreeSetupFailureMarksOrderFailedAndContinues(t *testing.T) {
	projectDir := t.TempDir()
	runtimeDir := filepath.Join(projectDir, ".noodle")
	if err := os.MkdirAll(runtimeDir, 0o755); err != nil {
		t.Fatalf("mkdir runtime: %v", err)
	}
	orders := OrdersFile{Orders: []Order{
		testOrder("42", "execute", "execute", "claude", "claude-opus-4-6"),
		testOrder("43", "execute", "execute", "claude", "claude-opus-4-6"),
	}}
	ordersPath := writeTestOrders(t, runtimeDir, orders)

	rt := newMockRuntime()
	wt := &fakeWorktree{
		createErrByName: map[string]error{
			"42-0-execute": errors.New("worktree directory is locked"),
		},
	}
	cfg := config.DefaultConfig()
	cfg.Concurrency.MaxConcurrency = 2
	l := New(projectDir, "noodle", cfg, Dependencies{
		Runtimes:   map[string]loopruntime.Runtime{"process": rt},
		Worktree:   wt,
		Adapter:    &fakeAdapterRunner{},
		Mise:       &fakeMise{},
		Monitor:    fakeMonitor{},
		Registry:   testLoopRegistry(),
		Now:        time.Now,
		OrdersFile: ordersPath,
	})

	if err := l.Cycle(context.Background()); err != nil {
		t.Fatalf("cycle returned an error after an order-local worktree setup failure: %v", err)
	}
	if len(rt.calls) != 1 {
		t.Fatalf("dispatch calls = %d, want the unaffected order to dispatch once", len(rt.calls))
	}

	got, err := readOrders(ordersPath)
	if err != nil {
		t.Fatalf("read orders: %v", err)
	}
	byID := make(map[string]Order, len(got.Orders))
	for _, order := range got.Orders {
		byID[order.ID] = order
	}
	if order := byID["42"]; order.Status != OrderStatusFailed || order.Stages[0].Status != StageStatusFailed {
		t.Fatalf("locked-worktree order = %#v, want failed order and stage", order)
	}
	if order := byID["43"]; order.Status != OrderStatusActive || order.Stages[0].Status != StageStatusActive {
		t.Fatalf("unaffected order = %#v, want active order and stage", order)
	}
}
