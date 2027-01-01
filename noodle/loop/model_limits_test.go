package loop

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/poteto/noodle/config"
	"github.com/poteto/noodle/internal/state"
	"github.com/poteto/noodle/mise"
)

func testPools(sweCap, gptCap int) []config.ModelPoolDefinition {
	return []config.ModelPoolDefinition{
		{Key: "swe", Label: "SWE", Models: []string{"swe-2-1-medium", "swe-2-medium"}, MaxConcurrent: sweCap},
		{Key: "gpt", Label: "GPT-6 Luna", Models: []string{"gpt-6-luna-medium"}, MaxConcurrent: gptCap},
	}
}

func TestFilterModelPoolCandidatesSchedulerDoesNotConsumeWorkerBudget(t *testing.T) {
	now := time.Date(2026, 1, 2, 15, 0, 0, 0, time.UTC)
	candidates := []dispatchCandidate{
		{OrderID: "schedule", Stage: Stage{TaskKey: "schedule", Skill: "schedule", Provider: "devin", Model: "swe-2-1-medium"}},
		{OrderID: "worker-a", Stage: Stage{Provider: "devin", Model: "swe-2-1-medium"}},
		{OrderID: "worker-b", Stage: Stage{Provider: "devin", Model: "gpt-6-luna-medium"}},
	}

	priority := []string{"swe-2-1-medium", "swe-2-medium", "gpt-6-luna-medium"}
	got := filterModelPoolCandidates(candidates, 1, nil, nil, testPools(2, 2), priority, now)
	if len(got) != 2 {
		t.Fatalf("selected candidates = %#v, want scheduler plus one worker", got)
	}
	if got[0].OrderID != "schedule" {
		t.Fatalf("first selected candidate = %q, want scheduler", got[0].OrderID)
	}
	if got[1].OrderID != "worker-a" {
		t.Fatalf("second selected candidate = %q, want worker-a", got[1].OrderID)
	}
}

func TestFilterModelPoolCandidatesSchedulerStillRunsWhenWorkerBudgetFull(t *testing.T) {
	now := time.Date(2026, 1, 2, 15, 0, 0, 0, time.UTC)
	candidates := []dispatchCandidate{
		{OrderID: "schedule", Stage: Stage{TaskKey: "schedule", Skill: "schedule", Provider: "devin", Model: "swe-2-1-medium"}},
		{OrderID: "worker-a", Stage: Stage{Provider: "devin", Model: "swe-2-1-medium"}},
	}

	priority := []string{"swe-2-1-medium", "swe-2-medium", "gpt-6-luna-medium"}
	got := filterModelPoolCandidates(candidates, 0, nil, nil, testPools(2, 2), priority, now)
	if len(got) != 1 || got[0].OrderID != "schedule" {
		t.Fatalf("selected candidates = %#v, want only scheduler", got)
	}
}

func TestActiveWorkerSessionCountExcludesScheduler(t *testing.T) {
	projectDir := t.TempDir()
	l := New(projectDir, "noodle", config.DefaultConfig(), Dependencies{
		Registry: testLoopRegistry(),
	})
	l.cooks.activeCooksByOrder["schedule"] = &cookHandle{
		cookIdentity: cookIdentity{
			orderID: "schedule",
			stage:   Stage{TaskKey: "schedule", Skill: "schedule"},
		},
	}
	l.cooks.activeCooksByOrder["worker-a"] = &cookHandle{
		cookIdentity: cookIdentity{
			orderID: "worker-a",
			stage:   Stage{TaskKey: "execute", Skill: "execute"},
		},
	}
	l.cooks.adoptedTargets["schedule"] = "scheduler-session"
	l.cooks.adoptedTargets["worker-b"] = "worker-session"

	if got := l.activeWorkerSessionCount(); got != 2 {
		t.Fatalf("active worker sessions = %d, want 2", got)
	}

	cfg := config.DefaultConfig()
	cfg.Concurrency.MaxConcurrency = 1
	l.config = cfg
	delete(l.cooks.activeCooksByOrder, "worker-a")
	delete(l.cooks.adoptedTargets, "worker-b")
	if l.atMaxConcurrency() {
		t.Fatal("scheduler sessions must not consume the worker concurrency budget")
	}
}

func TestFilterModelPoolCandidatesCapsSWEAndGPTIndependently(t *testing.T) {
	now := time.Date(2026, 1, 2, 15, 0, 0, 0, time.UTC)
	candidates := []dispatchCandidate{
		{OrderID: "swe-a", Stage: Stage{Provider: "devin", Model: "swe-2-1-medium"}},
		{OrderID: "swe-b", Stage: Stage{Provider: "devin", Model: "swe-2-1-medium"}},
		{OrderID: "swe-c", Stage: Stage{Provider: "devin", Model: "swe-2-medium"}},
		{OrderID: "swe-d", Stage: Stage{Provider: "devin", Model: "swe-2-medium"}},
		{OrderID: "gpt-a", Stage: Stage{Provider: "devin", Model: "gpt-6-luna-medium"}},
		{OrderID: "gpt-b", Stage: Stage{Provider: "devin", Model: "gpt-6-luna-medium"}},
	}

	priority := []string{"swe-2-1-medium", "swe-2-medium", "gpt-6-luna-medium"}
	got := filterModelPoolCandidates(candidates, 4, nil, nil, testPools(2, 2), priority, now)
	if len(got) != 4 {
		t.Fatalf("selected %d candidates, want 4", len(got))
	}
	counts := map[string]int{}
	for _, candidate := range got {
		counts[config.DevinModelPoolFor(candidate.Stage.Model)]++
	}
	if counts["swe"] != 2 || counts["gpt"] != 2 {
		t.Fatalf("selected pool counts = %#v, want 2 SWE and 2 GPT", counts)
	}
}

func TestFilterModelPoolCandidatesSkipsCoolingPool(t *testing.T) {
	now := time.Date(2026, 1, 2, 15, 0, 0, 0, time.UTC)
	candidates := []dispatchCandidate{
		{OrderID: "swe-a", Stage: Stage{Provider: "devin", Model: "swe-2-1-medium"}},
		{OrderID: "gpt-a", Stage: Stage{Provider: "devin", Model: "gpt-6-luna-medium"}},
	}
	cooldowns := map[string]time.Time{"swe": now.Add(time.Minute)}

	priority := []string{"swe-2-1-medium", "swe-2-medium", "gpt-6-luna-medium"}
	got := filterModelPoolCandidates(candidates, 2, nil, cooldowns, config.DevinModelPools(), priority, now)
	if len(got) != 1 || got[0].OrderID != "gpt-a" {
		t.Fatalf("selected candidates = %#v, want only GPT while SWE is cooling", got)
	}
}

func TestFilterModelPoolCandidatesRoutesUnassignedWorkToAvailableFallback(t *testing.T) {
	now := time.Date(2026, 1, 2, 15, 0, 0, 0, time.UTC)
	candidates := []dispatchCandidate{
		{OrderID: "new-a", Stage: Stage{Provider: "devin"}, ModelInherited: true},
		{OrderID: "new-b", Stage: Stage{Provider: "devin"}, ModelInherited: true},
	}
	priority := []string{"swe-2-1-medium", "swe-2-medium", "gpt-6-luna-medium"}

	got := filterModelPoolCandidates(
		candidates,
		2,
		map[string]int{"swe": 2},
		nil,
		testPools(2, 2),
		priority,
		now,
	)
	if len(got) != 2 {
		t.Fatalf("selected candidates = %d, want both candidates", len(got))
	}
	for _, candidate := range got {
		if candidate.Stage.Model != "gpt-6-luna-medium" {
			t.Fatalf("model for %s = %q, want available GPT fallback", candidate.OrderID, candidate.Stage.Model)
		}
	}
}

func TestAssignedStageModelRemainsPinnedAfterDispatchSelection(t *testing.T) {
	now := time.Date(2026, 1, 2, 15, 0, 0, 0, time.UTC)
	cfg := scheduleRecoveryConfig()
	order := Order{
		ID:     "order-model-pin",
		Status: OrderStatusActive,
		Stages: []Stage{{TaskKey: "execute", Status: StageStatusPending}},
	}
	l, ordersPath := newScheduleRecoveryTestLoop(t, cfg, OrdersFile{Orders: []Order{order}}, &now)

	if err := l.ensureOrderStageRouting(order.ID, 0, "devin", "gpt-6-luna-medium"); err != nil {
		t.Fatalf("assign selected model: %v", err)
	}
	if err := l.ensureOrderStageRouting(order.ID, 0, "devin", "swe-2-1-medium"); err != nil {
		t.Fatalf("repeat routing assignment: %v", err)
	}
	orders, err := readOrders(ordersPath)
	if err != nil {
		t.Fatalf("read assigned order: %v", err)
	}
	stage := orders.Orders[0].Stages[0]
	if stage.Provider != "devin" || stage.Model != "gpt-6-luna-medium" {
		t.Fatalf("stage routing = %s/%s, want pinned Devin GPT model", stage.Provider, stage.Model)
	}
}

func TestPlanCycleSpawnsUsesRoleModelAfterRoutingDefaults(t *testing.T) {
	now := time.Date(2026, 1, 2, 15, 0, 0, 0, time.UTC)
	cfg := scheduleRecoveryConfig()
	assignments := config.DefaultModelAssignments(cfg.Routing.Defaults)
	assignments, err := assignments.WithModel(config.ModelRoleAI1, "gpt-6-luna-medium")
	if err != nil {
		t.Fatalf("set AI 1 model: %v", err)
	}
	cfg.Routing.Assignments = assignments
	order := Order{
		ID:     "order-role-routing",
		Status: OrderStatusActive,
		Stages: []Stage{{TaskKey: "execute", Status: StageStatusPending}},
	}
	l, _ := newScheduleRecoveryTestLoop(t, cfg, OrdersFile{Orders: []Order{order}}, &now)
	orders := OrdersFile{Orders: []Order{order}}
	if err := l.applyRoutingDefaults(&orders); err != nil {
		t.Fatalf("apply routing defaults: %v", err)
	}
	if !extraBool(orders.Orders[0].Stages[0].Extra, "model_inherited") {
		t.Fatal("defaulted model was not marked inherited before dispatch")
	}

	candidates, err := l.planCycleSpawns(orders, mise.Brief{}, 5)
	if err != nil {
		t.Fatalf("planCycleSpawns: %v", err)
	}
	if len(candidates) != 1 {
		t.Fatalf("planned candidates = %d, want 1", len(candidates))
	}
	candidate := candidates[0]
	if candidate.ModelRole != config.ModelRoleAI1 || candidate.Stage.Model != "gpt-6-luna-medium" {
		t.Fatalf("candidate routing = role %q model %q, want AI 1 GPT-6", candidate.ModelRole, candidate.Stage.Model)
	}
	if !candidate.ModelInherited {
		t.Fatal("candidate should retain inherited-model provenance until dispatch persistence")
	}
}

func TestPlanCycleSpawnsUsesAllFourIndependentAgentRoles(t *testing.T) {
	now := time.Date(2026, 1, 2, 15, 0, 0, 0, time.UTC)
	cfg := scheduleRecoveryConfig()
	cfg.Concurrency.MaxConcurrency = 4
	assignments := config.DefaultModelAssignments(cfg.Routing.Defaults)
	var err error
	for role, model := range map[string]string{
		config.ModelRoleAI2: "gpt-6-luna-medium",
		config.ModelRoleAI3: "swe-2-medium",
		config.ModelRoleAI4: "gpt-6-luna-medium",
	} {
		assignments, err = assignments.WithModel(role, model)
		if err != nil {
			t.Fatalf("set %s model: %v", role, err)
		}
	}
	cfg.Routing.Assignments = assignments

	orders := OrdersFile{Orders: []Order{
		{ID: "order-ai-1", Status: OrderStatusActive, Stages: []Stage{{TaskKey: "execute", Status: StageStatusPending}}},
		{ID: "order-ai-2", Status: OrderStatusActive, Stages: []Stage{{TaskKey: "execute", Status: StageStatusPending}}},
		{ID: "order-ai-3", Status: OrderStatusActive, Stages: []Stage{{TaskKey: "execute", Status: StageStatusPending}}},
		{ID: "order-ai-4", Status: OrderStatusActive, Stages: []Stage{{TaskKey: "execute", Status: StageStatusPending}}},
	}}
	l, _ := newScheduleRecoveryTestLoop(t, cfg, orders, &now)
	if err := l.applyRoutingDefaults(&orders); err != nil {
		t.Fatalf("apply routing defaults: %v", err)
	}

	candidates, err := l.planCycleSpawns(orders, mise.Brief{}, 4)
	if err != nil {
		t.Fatalf("planCycleSpawns: %v", err)
	}
	if len(candidates) != 4 {
		t.Fatalf("planned candidates = %d, want 4", len(candidates))
	}
	wantModels := map[string]string{
		config.ModelRoleAI1: "swe-2-1-medium",
		config.ModelRoleAI2: "gpt-6-luna-medium",
		config.ModelRoleAI3: "swe-2-medium",
		config.ModelRoleAI4: "gpt-6-luna-medium",
	}
	gotModels := make(map[string]string, len(candidates))
	for _, candidate := range candidates {
		gotModels[candidate.ModelRole] = candidate.Stage.Model
	}
	for role, model := range wantModels {
		if gotModels[role] != model {
			t.Errorf("%s model = %q, want %q", role, gotModels[role], model)
		}
	}
}

func TestPlanCycleSpawnsUsesSchedulerAssignment(t *testing.T) {
	now := time.Date(2026, 1, 2, 15, 0, 0, 0, time.UTC)
	cfg := scheduleRecoveryConfig()
	assignments := config.DefaultModelAssignments(cfg.Routing.Defaults)
	assignments, err := assignments.WithModel(config.ModelRoleScheduler, "gpt-6-luna-medium")
	if err != nil {
		t.Fatalf("set scheduler model: %v", err)
	}
	cfg.Routing.Assignments = assignments
	order := scheduleOrder(cfg, "")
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
	if candidate := candidates[0]; candidate.ModelRole != config.ModelRoleScheduler || candidate.Stage.Model != "gpt-6-luna-medium" {
		t.Fatalf("scheduler candidate = role %q model %q, want scheduler GPT-6", candidate.ModelRole, candidate.Stage.Model)
	}
}

func TestPlanCycleSpawnsDoesNotApplyDevinRoleToExplicitOtherProvider(t *testing.T) {
	now := time.Date(2026, 1, 2, 15, 0, 0, 0, time.UTC)
	cfg := scheduleRecoveryConfig()
	order := Order{
		ID:     "order-explicit-provider",
		Status: OrderStatusActive,
		Stages: []Stage{{
			TaskKey:  "execute",
			Provider: "claude",
			Model:    "claude-opus-4-6",
			Status:   StageStatusPending,
		}},
	}
	l, _ := newScheduleRecoveryTestLoop(t, cfg, OrdersFile{Orders: []Order{order}}, &now)

	candidates, err := l.planCycleSpawns(OrdersFile{Orders: []Order{order}}, mise.Brief{}, 1)
	if err != nil {
		t.Fatalf("planCycleSpawns: %v", err)
	}
	if len(candidates) != 1 {
		t.Fatalf("planned candidates = %d, want 1", len(candidates))
	}
	candidate := candidates[0]
	if candidate.ModelRole != "" || candidate.Stage.Provider != "claude" || candidate.Stage.Model != "claude-opus-4-6" {
		t.Fatalf("candidate routing = role %q provider %q model %q, want pinned Claude stage",
			candidate.ModelRole, candidate.Stage.Provider, candidate.Stage.Model)
	}
}

func TestParseRateLimitResetUsesProviderResetTime(t *testing.T) {
	now := time.Date(2026, 1, 2, 15, 0, 0, 0, time.UTC)

	got, ok := parseRateLimitReset(
		"Reached free model rate limit. Your limit will reset in 7 minutes.",
		now,
	)
	if !ok {
		t.Fatal("expected provider reset time to be parsed")
	}
	want := now.Add(7*time.Minute + modelRateLimitSafetyMargin)
	if !got.Equal(want) {
		t.Fatalf("reset time = %s, want %s", got, want)
	}

	got, ok = parseRateLimitReset("Your limit will reset at 15:10 UTC.", now)
	if !ok {
		t.Fatal("expected UTC reset clock to be parsed")
	}
	want = time.Date(2026, 1, 2, 15, 10, 0, 0, time.UTC).Add(modelRateLimitSafetyMargin)
	if !got.Equal(want) {
		t.Fatalf("clock reset time = %s, want %s", got, want)
	}
}

func TestFirstAvailableModelSkipsCoolingPool(t *testing.T) {
	now := time.Date(2026, 1, 2, 15, 0, 0, 0, time.UTC)
	cooldowns := map[string]time.Time{"swe": now.Add(time.Minute)}
	priority := []string{"swe-2-1-medium", "swe-2-medium", "gpt-6-luna-medium"}

	got := firstAvailableModel(priority, cooldowns, now)
	if got != "gpt-6-luna-medium" {
		t.Fatalf("available model = %q, want GPT fallback outside cooling SWE pool", got)
	}
}

func TestRateLimitRecoveryUsesAvailablePoolThenRestoresPriority(t *testing.T) {
	now := time.Date(2026, 1, 2, 15, 0, 0, 0, time.UTC)
	currentNow := now
	l := &Loop{
		config: config.Config{
			Routing: config.RoutingConfig{
				Defaults: config.ModelPolicy{
					Provider:       "devin",
					Model:          "swe-2-1-medium",
					FallbackModels: []string{"swe-2-medium", "gpt-6-luna-medium"},
				},
			},
		},
		deps: Dependencies{Now: func() time.Time { return currentNow }},
		modelLimits: modelLimitState{
			Pools: map[string]modelLimitRecord{
				"swe": {CooldownUntil: now.Add(7 * time.Minute)},
			},
		},
	}

	if got := l.rateLimitRecoveryModel("swe-2-1-medium", now); got != "gpt-6-luna-medium" {
		t.Fatalf("fallback during SWE cooldown = %q, want GPT", got)
	}
	currentNow = now.Add(8 * time.Minute)
	if got := l.rateLimitRecoveryModel("swe-2-1-medium", currentNow); got != "swe-2-1-medium" {
		t.Fatalf("model after SWE cooldown = %q, want default SWE-2.1", got)
	}
}

func TestRecordModelRateLimitPersistsProviderReset(t *testing.T) {
	now := time.Date(2026, 1, 2, 15, 0, 0, 0, time.UTC)
	runtimeDir := t.TempDir()
	l := &Loop{
		runtimeDir: runtimeDir,
		config: config.Config{
			Routing: config.RoutingConfig{Defaults: config.ModelPolicy{Provider: "devin"}},
		},
		deps: Dependencies{Now: func() time.Time { return now }},
		modelLimits: modelLimitState{
			Version: modelLimitStateVersion,
			Pools:   map[string]modelLimitRecord{},
		},
	}
	l.recordModelRateLimit(
		"devin",
		"swe-2-1-medium",
		"Reached free model rate limit. Your limit will reset in 7 minutes.",
	)

	path := filepath.Join(runtimeDir, modelLimitStateFilename)
	saved, err := readModelLimitState(path)
	if err != nil {
		t.Fatalf("read persisted model limits: %v", err)
	}
	got := saved.Pools["swe"].CooldownUntil
	want := now.Add(7*time.Minute + modelRateLimitSafetyMargin)
	if !got.Equal(want) {
		t.Fatalf("SWE cooldown = %s, want %s", got, want)
	}
}

func TestRecordModelRateLimitIgnoresUnclassifiedHTTP429(t *testing.T) {
	l := &Loop{
		runtimeDir: t.TempDir(),
		config: config.Config{
			Routing: config.RoutingConfig{Defaults: config.ModelPolicy{Provider: "devin"}},
		},
		modelLimits: modelLimitState{Pools: map[string]modelLimitRecord{}},
	}
	l.recordModelRateLimit("devin", "swe-2-1-medium", "GitHub API returned HTTP 429")
	if len(l.modelLimits.Pools) != 0 {
		t.Fatalf("model pool state = %#v, want no cooldown for unrelated HTTP 429", l.modelLimits.Pools)
	}
}

func TestModelPoolStatusIncludesActiveSessionsAndCooldown(t *testing.T) {
	now := time.Date(2026, 1, 2, 15, 0, 0, 0, time.UTC)
	l := &Loop{
		config: config.Config{
			Routing: config.RoutingConfig{Defaults: config.ModelPolicy{Provider: "devin"}},
		},
		deps: Dependencies{Now: func() time.Time { return now }},
		cooks: cookTracker{
			activeCooksByOrder: map[string]*cookHandle{
				"swe-order": {
					cookIdentity: cookIdentity{stage: Stage{Provider: "devin", Model: "swe-2-1-medium"}},
				},
			},
			adoptedTargets: map[string]string{"gpt-order": "session-gpt"},
		},
		canonical: state.State{
			Orders: map[string]state.OrderNode{
				"gpt-order": {
					Stages: []state.StageNode{{Provider: "devin", Model: "gpt-6-luna-medium", Status: state.StageRunning}},
				},
			},
		},
		modelLimits: modelLimitState{
			Pools: map[string]modelLimitRecord{
				"gpt": {
					CooldownUntil: now.Add(time.Minute),
					LastRateLimit: now,
					LastError:     "Free model rate limit",
				},
			},
		},
	}

	statuses := l.modelPoolStatuses()
	if len(statuses) != 2 {
		t.Fatalf("model pool statuses = %#v, want SWE and GPT", statuses)
	}
	if statuses[0].Active != 1 || statuses[0].CoolingDown {
		t.Fatalf("SWE status = %#v, want one active and ready", statuses[0])
	}
	if statuses[1].Active != 1 || !statuses[1].CoolingDown || statuses[1].LastError != "Free model rate limit" {
		t.Fatalf("GPT status = %#v, want one active and cooling", statuses[1])
	}
}
