package loop

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/poteto/noodle/config"
	"github.com/poteto/noodle/internal/state"
)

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
	got := filterModelPoolCandidates(candidates, 4, nil, nil, config.DevinModelPools(), priority, now)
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
		config.DevinModelPools(),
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
