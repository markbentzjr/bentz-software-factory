package loop

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/poteto/noodle/config"
	"github.com/poteto/noodle/mise"
	loopruntime "github.com/poteto/noodle/runtime"
)

func newScheduleRecoveryTestLoop(t *testing.T, cfg config.Config, orders OrdersFile, now *time.Time) (*Loop, string) {
	t.Helper()
	projectDir := t.TempDir()
	runtimeDir := filepath.Join(projectDir, ".noodle")
	if err := os.MkdirAll(runtimeDir, 0o755); err != nil {
		t.Fatalf("mkdir runtime: %v", err)
	}
	ordersPath := filepath.Join(runtimeDir, "orders.json")
	if err := writeOrdersAtomic(ordersPath, orders); err != nil {
		t.Fatalf("write orders: %v", err)
	}
	l := New(projectDir, "noodle", cfg, Dependencies{
		Runtimes:   map[string]loopruntime.Runtime{"process": newMockRuntime()},
		Worktree:   &fakeWorktree{},
		Adapter:    &fakeAdapterRunner{},
		Mise:       &fakeMise{},
		Monitor:    fakeMonitor{},
		Registry:   testLoopRegistry(),
		Now:        func() time.Time { return *now },
		OrdersFile: ordersPath,
	})
	return l, ordersPath
}

func scheduleRecoveryConfig() config.Config {
	cfg := config.DefaultConfig()
	cfg.Routing.Defaults.Provider = "devin"
	cfg.Routing.Defaults.Model = "swe-2-1-medium"
	cfg.Routing.Defaults.FallbackModels = []string{"swe-2-medium", "gpt-6-luna-medium"}
	cfg.Concurrency.MaxConcurrency = 1
	return cfg
}

func TestScheduleFailureRecordsReasonAndBackoffMetadata(t *testing.T) {
	start := time.Date(2026, 12, 31, 5, 38, 0, 0, time.UTC)
	now := start
	order := scheduleOrder(scheduleRecoveryConfig(), "")
	order.Stages[0].Status = StageStatusActive
	l, ordersPath := newScheduleRecoveryTestLoop(t, scheduleRecoveryConfig(), OrdersFile{Orders: []Order{order}}, &now)

	eventsDir := filepath.Join(l.runtimeDir, "sessions", "schedule-session")
	if err := os.MkdirAll(eventsDir, 0o755); err != nil {
		t.Fatalf("mkdir session events: %v", err)
	}
	providerError := map[string]any{
		"type": "action",
		"payload": map[string]any{
			"tool":    "Error",
			"message": "Reached free model rate limit. Please switch to a different model. Your limit will reset in 1 minute.",
		},
		"timestamp":  start,
		"session_id": "schedule-session",
	}
	eventData, err := json.Marshal(providerError)
	if err != nil {
		t.Fatalf("marshal provider error event: %v", err)
	}
	if err := os.WriteFile(filepath.Join(eventsDir, "events.ndjson"), append(eventData, '\n'), 0o644); err != nil {
		t.Fatalf("write provider error event: %v", err)
	}

	failedCook := &cookHandle{
		cookIdentity: cookIdentity{
			orderID:    scheduleOrderID,
			stageIndex: 0,
			stage:      order.Stages[0],
		},
		session: &mockSession{
			id:     "schedule-session",
			status: "failed",
			done:   make(chan struct{}),
		},
	}

	if err := l.handleCompletion(context.Background(), failedCook, StageResultFailed, "failed"); err != nil {
		t.Fatalf("handleCompletion: %v", err)
	}

	updated, err := readOrders(ordersPath)
	if err != nil {
		t.Fatalf("read orders: %v", err)
	}
	if len(updated.Orders) != 1 || len(updated.Orders[0].Stages) != 1 {
		t.Fatalf("unexpected orders shape: %+v", updated.Orders)
	}
	stage := updated.Orders[0].Stages[0]
	if updated.Orders[0].Status != OrderStatusFailed || stage.Status != StageStatusFailed {
		t.Fatalf("order/stage status = %q/%q, want failed/failed", updated.Orders[0].Status, stage.Status)
	}
	reason := extraString(stage.Extra, "failure_reason")
	if !strings.Contains(reason, "cook exited with status failed") {
		t.Fatalf("failure_reason = %q, want cook exit reason", reason)
	}
	if !strings.Contains(reason, "Reached free model rate limit") {
		t.Fatalf("failure_reason = %q, want provider rate-limit detail", reason)
	}
	retryAtRaw := extraString(stage.Extra, "schedule_retry_not_before")
	if retryAtRaw == "" {
		t.Fatal("schedule_retry_not_before missing after scheduler failure")
	}
	retryAt, err := time.Parse(time.RFC3339Nano, retryAtRaw)
	if err != nil {
		t.Fatalf("parse schedule_retry_not_before: %v", err)
	}
	if !retryAt.Equal(start) {
		t.Fatalf("schedule_retry_not_before = %s, want immediate fallback at %s", retryAt, start)
	}
	var attempts int
	if err := json.Unmarshal(stage.Extra["schedule_retry_attempts"], &attempts); err != nil {
		t.Fatalf("parse schedule_retry_attempts: %v", err)
	}
	if attempts != 1 {
		t.Fatalf("schedule_retry_attempts = %d, want 1", attempts)
	}
}

func TestFailedScheduleRequeuesOnlyAfterBackoff(t *testing.T) {
	start := time.Date(2026, 12, 31, 5, 38, 0, 0, time.UTC)
	now := start
	cfg := scheduleRecoveryConfig()
	order := scheduleOrder(cfg, "")
	order.Status = OrderStatusFailed
	order.Stages[0].Status = StageStatusFailed
	l, ordersPath := newScheduleRecoveryTestLoop(t, cfg, OrdersFile{Orders: []Order{order}}, &now)

	if _, shouldContinue, err := l.prepareOrdersForCycle(mise.Brief{}, nil, false); err != nil {
		t.Fatalf("prepareOrdersForCycle initial: %v", err)
	} else if !shouldContinue {
		t.Fatal("prepareOrdersForCycle initial should continue")
	}
	updated, err := readOrders(ordersPath)
	if err != nil {
		t.Fatalf("read orders initial: %v", err)
	}
	if updated.Orders[0].Status != OrderStatusFailed || updated.Orders[0].Stages[0].Status != StageStatusFailed {
		t.Fatalf("initial order/stage status = %q/%q, want failed/failed", updated.Orders[0].Status, updated.Orders[0].Stages[0].Status)
	}
	if retryAtRaw := extraString(updated.Orders[0].Stages[0].Extra, "schedule_retry_not_before"); retryAtRaw == "" {
		t.Fatal("initial observation should arm schedule_retry_not_before")
	}

	now = start.Add(119 * time.Second)
	if _, _, err := l.prepareOrdersForCycle(mise.Brief{}, nil, false); err != nil {
		t.Fatalf("prepareOrdersForCycle before deadline: %v", err)
	}
	updated, err = readOrders(ordersPath)
	if err != nil {
		t.Fatalf("read orders before deadline: %v", err)
	}
	if updated.Orders[0].Status != OrderStatusFailed || updated.Orders[0].Stages[0].Status != StageStatusFailed {
		t.Fatalf("before-deadline order/stage status = %q/%q, want failed/failed", updated.Orders[0].Status, updated.Orders[0].Stages[0].Status)
	}

	now = start.Add(121 * time.Second)
	orders, shouldContinue, err := l.prepareOrdersForCycle(mise.Brief{}, nil, false)
	if err != nil {
		t.Fatalf("prepareOrdersForCycle after deadline: %v", err)
	}
	if !shouldContinue {
		t.Fatal("prepareOrdersForCycle after deadline should continue")
	}
	if orders.Orders[0].Status != OrderStatusActive || orders.Orders[0].Stages[0].Status != StageStatusPending {
		t.Fatalf("after-deadline order/stage status = %q/%q, want active/pending", orders.Orders[0].Status, orders.Orders[0].Stages[0].Status)
	}

	candidates, err := l.planCycleSpawns(orders, mise.Brief{}, 1)
	if err != nil {
		t.Fatalf("planCycleSpawns: %v", err)
	}
	if len(candidates) != 1 || candidates[0].OrderID != scheduleOrderID {
		t.Fatalf("candidates = %+v, want one schedule candidate", candidates)
	}

	rt := l.deps.Runtimes["process"].(*mockRuntime)
	if err := l.spawnPlannedCandidates(context.Background(), candidates, orders); err != nil {
		t.Fatalf("spawnPlannedCandidates: %v", err)
	}
	if len(rt.calls) != 1 {
		t.Fatalf("dispatch calls = %d, want 1", len(rt.calls))
	}
	if rt.calls[0].RetryCount != 1 {
		t.Fatalf("retry count = %d, want 1", rt.calls[0].RetryCount)
	}
	if rt.calls[0].Provider != "devin" || rt.calls[0].Model != "swe-2-1-medium" {
		t.Fatalf("dispatch routing = %s/%s, want devin/swe-2-1-medium", rt.calls[0].Provider, rt.calls[0].Model)
	}
}

func TestRateLimitedScheduleAdvancesThroughConfiguredFallbacks(t *testing.T) {
	start := time.Date(2026, 12, 31, 5, 38, 0, 0, time.UTC)
	for _, test := range []struct {
		name        string
		current     string
		wantModel   string
		wantStatus  string
		wantExhaust bool
	}{
		{name: "default to first fallback", current: "swe-2-1-medium", wantModel: "swe-2-medium", wantStatus: "active"},
		{name: "first fallback to second fallback", current: "swe-2-medium", wantModel: "gpt-6-luna-medium", wantStatus: "active"},
		{name: "exhausted fallback chain parks schedule", current: "gpt-6-luna-medium", wantModel: "gpt-6-luna-medium", wantStatus: "failed", wantExhaust: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			now := start
			cfg := scheduleRecoveryConfig()
			order := scheduleOrder(cfg, "")
			order.Status = OrderStatusFailed
			order.Stages[0].Status = StageStatusFailed
			order.Stages[0].Model = test.current
			setStageExtraValue(&order.Stages[0], failureReasonExtraKey, "Reached free model rate limit")
			setStageExtraValue(&order.Stages[0], scheduleRetryAttemptsKey, 1)
			setStageExtraValue(&order.Stages[0], scheduleRetryNotBeforeKey, start.Format(time.RFC3339Nano))
			l, ordersPath := newScheduleRecoveryTestLoop(t, cfg, OrdersFile{Orders: []Order{order}}, &now)

			orders, shouldContinue, err := l.prepareOrdersForCycle(mise.Brief{}, nil, false)
			if err != nil {
				t.Fatalf("prepareOrdersForCycle: %v", err)
			}
			if !shouldContinue {
				t.Fatal("prepareOrdersForCycle should continue")
			}
			if got := string(orders.Orders[0].Status); got != test.wantStatus {
				t.Fatalf("order status = %q, want %q", got, test.wantStatus)
			}
			stage := orders.Orders[0].Stages[0]
			if stage.Model != test.wantModel {
				t.Fatalf("model = %q, want %q", stage.Model, test.wantModel)
			}
			if got := extraBool(stage.Extra, scheduleRetryExhaustedKey); got != test.wantExhaust {
				t.Fatalf("retry exhausted = %t, want %t", got, test.wantExhaust)
			}
			persisted, err := readOrders(ordersPath)
			if err != nil {
				t.Fatalf("read persisted orders: %v", err)
			}
			if persisted.Orders[0].Stages[0].Model != test.wantModel {
				t.Fatalf("persisted model = %q, want %q", persisted.Orders[0].Stages[0].Model, test.wantModel)
			}
		})
	}
}

func TestRateLimitedAgentUsesItsOwnFallbackAndPreservesCompletedStages(t *testing.T) {
	now := time.Date(2026, 1, 2, 15, 0, 0, 0, time.UTC)
	cfg := scheduleRecoveryConfig()
	assignments := config.DefaultModelAssignments(cfg.Routing.Defaults)
	assignments, err := assignments.WithModel(config.ModelRoleAI2, "gpt-6-luna-medium")
	if err != nil {
		t.Fatalf("set AI 2 model: %v", err)
	}
	cfg.Routing.Assignments = assignments
	order := Order{
		ID:     "order-agent-limit",
		Status: OrderStatusFailed,
		Stages: []Stage{
			{TaskKey: "execute", Model: "swe-2-1-medium", Status: StageStatusCompleted},
			{TaskKey: "execute", Model: "gpt-6-luna-medium", Status: StageStatusFailed},
			{TaskKey: "execute", Model: "swe-2-1-medium", Status: StageStatusPending},
		},
	}
	setStageExtraValue(&order.Stages[1], modelRoleExtraKey, config.ModelRoleAI2)
	setStageExtraValue(&order.Stages[1], failureReasonExtraKey, "Reached free model rate limit")
	l, _ := newScheduleRecoveryTestLoop(t, cfg, OrdersFile{Orders: []Order{order}}, &now)
	l.recordModelRateLimit("devin", "gpt-6-luna-medium", "Model rate limit; reset in 7 minutes")
	orders := OrdersFile{Orders: []Order{order}}

	if err := l.requeueDueFailedSchedule(&orders); err != nil {
		t.Fatalf("arm retry: %v", err)
	}
	if err := l.requeueDueFailedSchedule(&orders); err != nil {
		t.Fatalf("requeue agent: %v", err)
	}
	if orders.Orders[0].Status != OrderStatusActive {
		t.Fatalf("order status = %q, want active", orders.Orders[0].Status)
	}
	if orders.Orders[0].Stages[0].Status != StageStatusCompleted {
		t.Fatalf("completed stage status = %q, want completed", orders.Orders[0].Stages[0].Status)
	}
	retried := orders.Orders[0].Stages[1]
	if retried.Status != StageStatusPending || retried.Model != "swe-2-1-medium" {
		t.Fatalf("retried stage = %q/%q, want pending on AI 2's first fallback", retried.Status, retried.Model)
	}
	if extraString(retried.Extra, modelRoleExtraKey) != config.ModelRoleAI2 {
		t.Fatalf("retry role = %q, want AI 2", extraString(retried.Extra, modelRoleExtraKey))
	}
}

func TestRateLimitedAgentPausesUntilEveryFallbackPoolCanRetry(t *testing.T) {
	now := time.Date(2026, 1, 2, 15, 0, 0, 0, time.UTC)
	cooldown := now.Add(7 * time.Minute)
	cfg := scheduleRecoveryConfig()
	assignments := config.DefaultModelAssignments(cfg.Routing.Defaults)
	assignments, err := assignments.WithModel(config.ModelRoleAI2, "gpt-6-luna-medium")
	if err != nil {
		t.Fatalf("set AI 2 model: %v", err)
	}
	cfg.Routing.Assignments = assignments
	order := Order{
		ID:     "order-agent-paused",
		Status: OrderStatusFailed,
		Stages: []Stage{{
			TaskKey: "execute", Model: "gpt-6-luna-medium", Status: StageStatusFailed,
			Extra: map[string]json.RawMessage{},
		}},
	}
	setStageExtraValue(&order.Stages[0], modelRoleExtraKey, config.ModelRoleAI2)
	setStageExtraValue(&order.Stages[0], failureReasonExtraKey, "Reached free model rate limit")
	l, _ := newScheduleRecoveryTestLoop(t, cfg, OrdersFile{Orders: []Order{order}}, &now)
	l.modelLimits.Pools = map[string]modelLimitRecord{
		"swe": {CooldownUntil: cooldown},
		"gpt": {CooldownUntil: cooldown},
	}
	orders := OrdersFile{Orders: []Order{order}}

	if err := l.requeueDueFailedSchedule(&orders); err != nil {
		t.Fatalf("arm retry: %v", err)
	}
	if err := l.requeueDueFailedSchedule(&orders); err != nil {
		t.Fatalf("pause rate-limited agent: %v", err)
	}
	stage := orders.Orders[0].Stages[0]
	if orders.Orders[0].Status != OrderStatusFailed || stage.Status != StageStatusFailed {
		t.Fatalf("order/stage status = %q/%q, want paused failed state", orders.Orders[0].Status, stage.Status)
	}
	retryAt, err := time.Parse(time.RFC3339Nano, extraString(stage.Extra, scheduleRetryNotBeforeKey))
	if err != nil {
		t.Fatalf("parse pause deadline: %v", err)
	}
	if !retryAt.Equal(cooldown) {
		t.Fatalf("pause deadline = %s, want %s", retryAt, cooldown)
	}
}

func TestRateLimitedScheduleWaitsForEarliestPoolReset(t *testing.T) {
	start := time.Date(2026, 12, 31, 5, 38, 0, 0, time.UTC)
	now := start
	cfg := scheduleRecoveryConfig()
	order := scheduleOrder(cfg, "")
	order.Status = OrderStatusFailed
	order.Stages[0].Status = StageStatusFailed
	order.Stages[0].Model = "swe-2-1-medium"
	setStageExtraValue(&order.Stages[0], failureReasonExtraKey, "Reached free model rate limit")
	setStageExtraValue(&order.Stages[0], scheduleRetryAttemptsKey, 1)
	setStageExtraValue(&order.Stages[0], scheduleRetryNotBeforeKey, start.Format(time.RFC3339Nano))
	l, _ := newScheduleRecoveryTestLoop(t, cfg, OrdersFile{Orders: []Order{order}}, &now)
	l.modelLimits.Pools = map[string]modelLimitRecord{
		"swe": {CooldownUntil: start.Add(5 * time.Minute)},
		"gpt": {CooldownUntil: start.Add(10 * time.Minute)},
	}

	orders, shouldContinue, err := l.prepareOrdersForCycle(mise.Brief{}, nil, false)
	if err != nil {
		t.Fatalf("prepareOrdersForCycle during cooldown: %v", err)
	}
	if !shouldContinue {
		t.Fatal("prepareOrdersForCycle should continue")
	}
	stage := orders.Orders[0].Stages[0]
	if orders.Orders[0].Status != OrderStatusFailed || extraBool(stage.Extra, scheduleRetryExhaustedKey) {
		t.Fatalf("order during pool cooldown = %#v, want deferred without exhausted flag", orders.Orders[0])
	}
	retryAt, err := time.Parse(time.RFC3339Nano, extraString(stage.Extra, scheduleRetryNotBeforeKey))
	if err != nil {
		t.Fatalf("parse retry time: %v", err)
	}
	if want := start.Add(5 * time.Minute); !retryAt.Equal(want) {
		t.Fatalf("retry time = %s, want earliest pool reset %s", retryAt, want)
	}

	now = start.Add(6 * time.Minute)
	orders, _, err = l.prepareOrdersForCycle(mise.Brief{}, nil, false)
	if err != nil {
		t.Fatalf("prepareOrdersForCycle after first reset: %v", err)
	}
	if orders.Orders[0].Status != OrderStatusActive || orders.Orders[0].Stages[0].Model != "swe-2-1-medium" {
		t.Fatalf("order after first reset = %#v, want active on primary SWE model", orders.Orders[0])
	}
}

func TestFailedNonScheduleOrderDoesNotAutoRequeue(t *testing.T) {
	start := time.Date(2026, 12, 31, 5, 38, 0, 0, time.UTC)
	now := start
	cfg := scheduleRecoveryConfig()
	l, ordersPath := newScheduleRecoveryTestLoop(t, cfg, OrdersFile{Orders: []Order{{
		ID:     "order-1",
		Title:  "implementation work",
		Status: OrderStatusFailed,
		Stages: []Stage{{
			TaskKey:  "execute",
			Skill:    "execute",
			Provider: "devin",
			Model:    "swe-2-flash-medium",
			Status:   StageStatusFailed,
		}},
	}}}, &now)

	if _, _, err := l.prepareOrdersForCycle(mise.Brief{}, nil, false); err != nil {
		t.Fatalf("prepareOrdersForCycle: %v", err)
	}
	updated, err := readOrders(ordersPath)
	if err != nil {
		t.Fatalf("read orders: %v", err)
	}
	if updated.Orders[0].Status != OrderStatusFailed || updated.Orders[0].Stages[0].Status != StageStatusFailed {
		t.Fatalf("non-schedule order/stage status = %q/%q, want failed/failed", updated.Orders[0].Status, updated.Orders[0].Stages[0].Status)
	}
}

func TestLatestSessionErrorMessageIgnoresRecoveredToolErrors(t *testing.T) {
	start := time.Date(2026, 12, 31, 5, 38, 0, 0, time.UTC)
	now := start
	order := scheduleOrder(scheduleRecoveryConfig(), "")
	l, _ := newScheduleRecoveryTestLoop(t, scheduleRecoveryConfig(), OrdersFile{Orders: []Order{order}}, &now)

	sessionID := "recovered-error-session"
	eventsDir := filepath.Join(l.runtimeDir, "sessions", sessionID)
	if err := os.MkdirAll(eventsDir, 0o755); err != nil {
		t.Fatalf("mkdir session events: %v", err)
	}
	eventsPath := filepath.Join(eventsDir, "events.ndjson")
	appendAction := func(at time.Time, tool string, message string) {
		t.Helper()
		line, err := json.Marshal(map[string]any{
			"type":       "action",
			"payload":    map[string]any{"tool": tool, "message": message},
			"timestamp":  at,
			"session_id": sessionID,
		})
		if err != nil {
			t.Fatalf("marshal action event: %v", err)
		}
		f, err := os.OpenFile(eventsPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
		if err != nil {
			t.Fatalf("open events: %v", err)
		}
		if _, err := f.Write(append(line, '\n')); err != nil {
			_ = f.Close()
			t.Fatalf("append event: %v", err)
		}
		if err := f.Close(); err != nil {
			t.Fatalf("close events: %v", err)
		}
	}

	appendAction(start, "Error", "Inspect target repository failed")
	for i := 0; i < 6; i++ {
		appendAction(start.Add(time.Duration(i+1)*time.Minute), "Bash", "recovered work continued")
	}
	if got := l.latestSessionErrorMessage(sessionID); got != "" {
		t.Fatalf("latestSessionErrorMessage = %q, want recovered tool error ignored", got)
	}

	appendAction(start.Add(7*time.Minute), "Error", "Reached free model rate limit. Please switch to a different model.")
	if got := l.latestSessionErrorMessage(sessionID); !strings.Contains(got, "Reached free model rate limit") {
		t.Fatalf("latestSessionErrorMessage = %q, want terminal rate-limit detail", got)
	}
}

func TestCycleBacklogSyncFailureDegradesAndContinues(t *testing.T) {
	projectDir := t.TempDir()
	runtimeDir := filepath.Join(projectDir, ".noodle")
	if err := os.MkdirAll(runtimeDir, 0o755); err != nil {
		t.Fatalf("mkdir runtime: %v", err)
	}
	ordersPath := filepath.Join(runtimeDir, "orders.json")
	if err := writeOrdersAtomic(ordersPath, OrdersFile{}); err != nil {
		t.Fatalf("write orders: %v", err)
	}

	syncErr := &mise.SyncError{Err: errors.New("exec: device or resource busy")}
	fake := &fakeMise{err: syncErr}
	l := New(projectDir, "noodle", scheduleRecoveryConfig(), Dependencies{
		Runtimes:   map[string]loopruntime.Runtime{"process": newMockRuntime()},
		Worktree:   &fakeWorktree{},
		Adapter:    &fakeAdapterRunner{},
		Mise:       fake,
		Monitor:    fakeMonitor{},
		Registry:   testLoopRegistry(),
		Now:        time.Now,
		OrdersFile: ordersPath,
	})

	if err := l.Cycle(context.Background()); err != nil {
		t.Fatalf("Cycle returned hard error for transient backlog sync failure: %v", err)
	}
	if l.lastLoopFailure == nil {
		t.Fatal("lastLoopFailure = nil, want degraded failure classification")
	}
	if l.lastLoopFailure.Class != CycleFailureClassDegradeContinue {
		t.Fatalf("lastLoopFailure class = %q, want %q", l.lastLoopFailure.Class, CycleFailureClassDegradeContinue)
	}

	if err := l.Cycle(context.Background()); err != nil {
		t.Fatalf("second Cycle returned hard error for transient backlog sync failure: %v", err)
	}
	if fake.calls != 2 {
		t.Fatalf("mise build calls = %d, want 2", fake.calls)
	}
	events := readNDJSON(t, filepath.Join(runtimeDir, "loop-events.ndjson"))
	if got := len(findEvents(events, LoopEventSyncDegraded)); got != 1 {
		t.Fatalf("sync.degraded events = %d, want 1 throttled event for repeated identical failure", got)
	}
}

func TestCycleNonSyncMiseFailureRemainsHard(t *testing.T) {
	projectDir := t.TempDir()
	runtimeDir := filepath.Join(projectDir, ".noodle")
	if err := os.MkdirAll(runtimeDir, 0o755); err != nil {
		t.Fatalf("mkdir runtime: %v", err)
	}
	ordersPath := filepath.Join(runtimeDir, "orders.json")
	if err := writeOrdersAtomic(ordersPath, OrdersFile{}); err != nil {
		t.Fatalf("write orders: %v", err)
	}

	l := New(projectDir, "noodle", scheduleRecoveryConfig(), Dependencies{
		Runtimes:   map[string]loopruntime.Runtime{"process": newMockRuntime()},
		Worktree:   &fakeWorktree{},
		Adapter:    &fakeAdapterRunner{},
		Mise:       &fakeMise{err: errors.New("tickets state corrupt")},
		Monitor:    fakeMonitor{},
		Registry:   testLoopRegistry(),
		Now:        time.Now,
		OrdersFile: ordersPath,
	})

	err := l.Cycle(context.Background())
	if err == nil {
		t.Fatal("Cycle = nil, want hard error for non-sync mise failure")
	}
	if l.lastLoopFailure == nil || l.lastLoopFailure.Class != CycleFailureClassSystemHard {
		t.Fatalf("lastLoopFailure = %+v, want system-hard classification", l.lastLoopFailure)
	}
}
