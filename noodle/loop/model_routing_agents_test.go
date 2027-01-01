package loop

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/poteto/noodle/config"
	"github.com/poteto/noodle/mise"
)

func dispatchTestOrder(id string) Order {
	return Order{
		ID:     id,
		Status: OrderStatusActive,
		Stages: []Stage{{TaskKey: "execute", Status: StageStatusPending}},
	}
}

func TestPlanCycleSpawnsSkipsDisabledAgentRoles(t *testing.T) {
	now := time.Date(2026, 1, 2, 15, 0, 0, 0, time.UTC)
	cfg := scheduleRecoveryConfig()
	cfg.Concurrency.MaxConcurrency = 4
	assignments := config.DefaultModelAssignments(cfg.Routing.Defaults)
	assignments.Agents[0].Disabled = true
	cfg.Routing.Assignments = assignments

	orders := OrdersFile{Orders: []Order{dispatchTestOrder("order-disabled-1"), dispatchTestOrder("order-disabled-2")}}
	l, _ := newScheduleRecoveryTestLoop(t, cfg, orders, &now)
	if err := l.applyRoutingDefaults(&orders); err != nil {
		t.Fatalf("apply routing defaults: %v", err)
	}

	candidates, err := l.planCycleSpawns(orders, mise.Brief{}, 4)
	if err != nil {
		t.Fatalf("planCycleSpawns: %v", err)
	}
	if len(candidates) != 2 {
		t.Fatalf("planned candidates = %d, want 2", len(candidates))
	}
	for _, candidate := range candidates {
		if candidate.ModelRole == config.ModelRoleAI1 {
			t.Fatalf("disabled AI 1 received dispatch candidate %+v", candidate)
		}
	}
	if candidates[0].ModelRole != config.ModelRoleAI2 {
		t.Fatalf("first free role = %q, want AI 2 while AI 1 is disabled", candidates[0].ModelRole)
	}
}

func TestPlanCycleSpawnsCountsOnlyWorkerBusySessionsTowardCapacity(t *testing.T) {
	now := time.Date(2026, 1, 2, 15, 0, 0, 0, time.UTC)
	cfg := scheduleRecoveryConfig()
	schedulerOrder := scheduleOrder(cfg, "")
	schedulerOrder.Stages[0].Status = StageStatusActive
	workerOrder := dispatchTestOrder("order-worker-after-scheduler")
	orders := OrdersFile{Orders: []Order{schedulerOrder, workerOrder}}
	l, _ := newScheduleRecoveryTestLoop(t, cfg, orders, &now)
	if err := l.applyRoutingDefaults(&orders); err != nil {
		t.Fatalf("apply routing defaults: %v", err)
	}

	candidates, err := l.planCycleSpawns(orders, mise.Brief{}, 1)
	if err != nil {
		t.Fatalf("planCycleSpawns: %v", err)
	}
	if len(candidates) != 1 || candidates[0].OrderID != workerOrder.ID {
		t.Fatalf("planned candidates = %+v, want only worker order %q", candidates, workerOrder.ID)
	}
	if candidates[0].ModelRole == config.ModelRoleScheduler {
		t.Fatalf("worker candidate used scheduler role: %+v", candidates[0])
	}
}

func TestPlanCycleSpawnsStopsWhenEveryAgentRoleDisabled(t *testing.T) {
	now := time.Date(2026, 1, 2, 15, 0, 0, 0, time.UTC)
	cfg := scheduleRecoveryConfig()
	assignments := config.DefaultModelAssignments(cfg.Routing.Defaults)
	for i := range assignments.Agents {
		assignments.Agents[i].Disabled = true
	}
	cfg.Routing.Assignments = assignments

	order := dispatchTestOrder("order-all-disabled")
	l, _ := newScheduleRecoveryTestLoop(t, cfg, OrdersFile{Orders: []Order{order}}, &now)
	orders := OrdersFile{Orders: []Order{order}}
	if err := l.applyRoutingDefaults(&orders); err != nil {
		t.Fatalf("apply routing defaults: %v", err)
	}

	candidates, err := l.planCycleSpawns(orders, mise.Brief{}, 5)
	if err != nil {
		t.Fatalf("planCycleSpawns: %v", err)
	}
	if len(candidates) != 0 {
		t.Fatalf("planned candidates = %d, want none with all agents disabled", len(candidates))
	}
}

func TestPlanCycleSpawnsResolvesUseDefaultsAssignment(t *testing.T) {
	now := time.Date(2026, 1, 2, 15, 0, 0, 0, time.UTC)
	cfg := scheduleRecoveryConfig()
	assignments := config.DefaultModelAssignments(cfg.Routing.Defaults)
	assignments.Agents[0] = config.ModelAssignment{Role: config.ModelRoleAI1, UseDefaults: true}
	cfg.Routing.Assignments = assignments

	order := dispatchTestOrder("order-use-defaults")
	l, _ := newScheduleRecoveryTestLoop(t, cfg, OrdersFile{Orders: []Order{order}}, &now)
	orders := OrdersFile{Orders: []Order{order}}
	if err := l.applyRoutingDefaults(&orders); err != nil {
		t.Fatalf("apply routing defaults: %v", err)
	}

	candidates, err := l.planCycleSpawns(orders, mise.Brief{}, 1)
	if err != nil {
		t.Fatalf("planCycleSpawns: %v", err)
	}
	if len(candidates) != 1 {
		t.Fatalf("planned candidates = %d, want 1", len(candidates))
	}
	candidate := candidates[0]
	if candidate.ModelRole != config.ModelRoleAI1 || candidate.Stage.Model != "swe-2-1-medium" {
		t.Fatalf("candidate = role %q model %q, want AI 1 on the routing default", candidate.ModelRole, candidate.Stage.Model)
	}
	wantPriority := []string{"swe-2-1-medium", "swe-2-medium", "gpt-6-luna-medium"}
	if len(candidate.ModelPriority) != len(wantPriority) {
		t.Fatalf("candidate priority = %#v, want %#v", candidate.ModelPriority, wantPriority)
	}
	for i, model := range wantPriority {
		if candidate.ModelPriority[i] != model {
			t.Fatalf("candidate priority = %#v, want %#v", candidate.ModelPriority, wantPriority)
		}
	}
}

func TestPlanCycleSpawnsCarriesMaxSubagents(t *testing.T) {
	now := time.Date(2026, 1, 2, 15, 0, 0, 0, time.UTC)
	cfg := scheduleRecoveryConfig()
	assignments := config.DefaultModelAssignments(cfg.Routing.Defaults)
	assignments.Agents[0].MaxSubagents = 3
	cfg.Routing.Assignments = assignments

	order := dispatchTestOrder("order-subagent-cap")
	l, _ := newScheduleRecoveryTestLoop(t, cfg, OrdersFile{Orders: []Order{order}}, &now)
	orders := OrdersFile{Orders: []Order{order}}
	if err := l.applyRoutingDefaults(&orders); err != nil {
		t.Fatalf("apply routing defaults: %v", err)
	}

	candidates, err := l.planCycleSpawns(orders, mise.Brief{}, 1)
	if err != nil {
		t.Fatalf("planCycleSpawns: %v", err)
	}
	if len(candidates) != 1 || candidates[0].MaxSubagents != 3 {
		t.Fatalf("candidate max subagents = %+v, want 3", candidates)
	}
}

func TestReloadModelAssignmentsAppliesPersistedChanges(t *testing.T) {
	cfg := scheduleRecoveryConfig()
	l := New(t.TempDir(), "noodle", cfg, Dependencies{})

	assignments := config.DefaultModelAssignments(cfg.Routing.Defaults)
	updated, role, err := assignments.AddAgent()
	if err != nil {
		t.Fatalf("AddAgent: %v", err)
	}
	if role != config.ModelRoleAI5 {
		t.Fatalf("AddAgent claimed %q, want ai-5", role)
	}
	updated.Agents[1].Disabled = true
	if err := config.WriteModelAssignments(l.runtimeDir, updated); err != nil {
		t.Fatalf("write assignments: %v", err)
	}

	cmd, err := json.Marshal(ControlCommand{ID: "reload-1", Action: "reload-model-assignments"})
	if err != nil {
		t.Fatalf("marshal command: %v", err)
	}
	ack := l.processControlLine(string(cmd))
	if ack.Status != "ok" {
		t.Fatalf("control status = %q, want ok: %s", ack.Status, ack.Message)
	}
	if got := len(l.config.Routing.Assignments.Agents); got != 5 {
		t.Fatalf("configured agents = %d, want 5", got)
	}
	if !l.config.Routing.Assignments.Agents[1].Disabled {
		t.Fatal("AI 2 should be disabled after reload")
	}
}

func TestSetMaxConcurrencyAllowsOneThroughTen(t *testing.T) {
	l := &Loop{}
	for _, value := range []string{"1", "4", "10"} {
		if err := l.controlSetMaxConcurrency(value); err != nil {
			t.Fatalf("set-max-concurrency %q: %v", value, err)
		}
	}
	for _, value := range []string{"0", "11", "-2"} {
		if err := l.controlSetMaxConcurrency(value); err == nil {
			t.Fatalf("set-max-concurrency %q accepted, want rejection", value)
		}
	}
}
