package loop

import (
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/poteto/noodle/internal/ingest"
	"github.com/poteto/noodle/internal/reducer"
	"github.com/poteto/noodle/internal/state"
	"github.com/poteto/noodle/internal/statever"
)

func TestCanonicalMutationExecutorSnapshotFirstRecovery(t *testing.T) {
	tests := []struct {
		name  string
		crash func(*canonicalMutationTestHooks)
	}{
		{
			name: "before snapshot write",
			crash: func(hooks *canonicalMutationTestHooks) {
				hooks.beforeSnapshotWrite = func() { panic("injected crash before snapshot") }
			},
		},
		{
			name: "after snapshot before projection",
			crash: func(hooks *canonicalMutationTestHooks) {
				hooks.afterSnapshotWrite = func() { panic("injected crash after snapshot") }
			},
		},
		{
			name: "after projection write",
			crash: func(hooks *canonicalMutationTestHooks) {
				hooks.afterProjection = func() { panic("injected crash after projection") }
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			runtimeDir := filepath.Join(t.TempDir(), ".noodle")
			loop := newCanonicalMutationTestLoop(t, runtimeDir)
			if err := loop.persistCanonicalCheckpoint(); err != nil {
				t.Fatalf("write initial snapshot: %v", err)
			}
			test.crash(&loop.canonicalMutationExecutor().testHooks)

			requireInjectedCrash(t, func() {
				loop.emitEventChecked(ingest.EventModeChanged, map[string]any{
					"mode": string(state.RunModeManual),
				})
			})

			recovered := newCanonicalMutationTestLoop(t, runtimeDir)
			loaded, err := recovered.loadCanonicalSnapshot()
			if err != nil || !loaded {
				t.Fatalf("load recovered snapshot: loaded=%v err=%v", loaded, err)
			}
			if test.name == "before snapshot write" {
				if got := recovered.canonical.Mode; got == state.RunModeManual {
					t.Fatalf("mutation became visible without a snapshot write: mode=%q", got)
				}
				if len(recovered.appliedMutations) != 0 {
					t.Fatalf("pre-snapshot crash persisted registry entries: %+v", recovered.appliedMutations)
				}
			} else {
				if got := recovered.canonical.Mode; got != state.RunModeManual {
					t.Fatalf("snapshot did not restore the applied mutation: mode=%q", got)
				}
				if len(recovered.appliedMutations) != 1 {
					t.Fatalf("snapshot registry count = %d, want 1", len(recovered.appliedMutations))
				}
				if err := recovered.canonicalMutationExecutor().EnsureProjection(); err != nil {
					t.Fatalf("regenerate projection after recovery: %v", err)
				}
				for _, name := range []string{"orders.json", "state.json"} {
					if _, err := os.Stat(filepath.Join(runtimeDir, name)); err != nil {
						t.Fatalf("recovered projection %s missing: %v", name, err)
					}
				}
			}
		})
	}
}

func TestCanonicalMutationExecutorIdempotencyAndConflict(t *testing.T) {
	loop := newCanonicalMutationTestLoop(t, filepath.Join(t.TempDir(), ".noodle"))

	firstMutation, err := NewCanonicalMutation(
		"control-command-42",
		ingest.EventModeChanged,
		map[string]any{"mode": string(state.RunModeManual)},
		"control",
		"switch to manual mode",
	)
	if err != nil {
		t.Fatalf("build first mutation: %v", err)
	}
	first := loop.canonicalMutationExecutor().Apply(firstMutation)
	if first.Outcome != MutationApplied || first.Err() != nil {
		t.Fatalf("first mutation result = %+v, err=%v", first, first.Err())
	}
	if len(loop.effectLedger.All()) != 0 {
		t.Fatalf("mode change unexpectedly emitted effects: %+v", loop.effectLedger.All())
	}

	duplicateMutation, err := NewCanonicalMutation(
		"control-command-42",
		ingest.EventModeChanged,
		map[string]any{"mode": string(state.RunModeManual)},
		"control",
		"switch to manual mode",
	)
	if err != nil {
		t.Fatalf("build duplicate mutation: %v", err)
	}
	duplicate := loop.canonicalMutationExecutor().Apply(duplicateMutation)
	if duplicate.Outcome != MutationDuplicateApplied || duplicate.CanonicalEventID != first.CanonicalEventID || duplicate.Err() != nil {
		t.Fatalf("duplicate mutation result = %+v, err=%v", duplicate, duplicate.Err())
	}
	if len(loop.appliedMutations) != 1 || loop.canonical.LastEventID != "1" {
		t.Fatalf("duplicate changed canonical state or registry: last_event_id=%q registry=%+v", loop.canonical.LastEventID, loop.appliedMutations)
	}

	conflictingMutation, err := NewCanonicalMutation(
		"control-command-42",
		ingest.EventModeChanged,
		map[string]any{"mode": string(state.RunModeAuto)},
		"control",
		"switch to manual mode",
	)
	if err != nil {
		t.Fatalf("build conflicting mutation: %v", err)
	}
	conflict := loop.canonicalMutationExecutor().Apply(conflictingMutation)
	if conflict.Outcome != MutationConflict || conflict.Failure == nil || conflict.Failure.Kind != MutationFailureConflict {
		t.Fatalf("conflicting mutation result = %+v", conflict)
	}
	if got := loop.canonical.Mode; got != state.RunModeManual {
		t.Fatalf("conflict changed canonical mode to %q", got)
	}

	snapshot, err := reducer.ReadSnapshot(loop.canonicalSnapshotPath())
	if err != nil {
		t.Fatalf("read durable snapshot: %v", err)
	}
	if got := snapshot.AppliedMutations[firstMutation.MutationID]; got.EventID != uint64(first.CanonicalEventID) || got.PayloadDigest != firstMutation.PayloadDigest {
		t.Fatalf("durable registry entry = %+v", got)
	}
	recovered := newCanonicalMutationTestLoop(t, loop.runtimeDir)
	loaded, err := recovered.loadCanonicalSnapshot()
	if err != nil || !loaded {
		t.Fatalf("load snapshot with applied registry: loaded=%v err=%v", loaded, err)
	}
	replayed := recovered.canonicalMutationExecutor().Apply(duplicateMutation)
	if replayed.Outcome != MutationDuplicateApplied || replayed.CanonicalEventID != first.CanonicalEventID || replayed.Err() != nil {
		t.Fatalf("replayed mutation after restart = %+v, err=%v", replayed, replayed.Err())
	}
}

func TestCanonicalMutationExecutorReturnsTypedPersistenceAndProjectionFailures(t *testing.T) {
	t.Run("snapshot persistence", func(t *testing.T) {
		root := t.TempDir()
		blockedPath := filepath.Join(root, "not-a-directory")
		if err := os.WriteFile(blockedPath, []byte("file"), 0o644); err != nil {
			t.Fatalf("create blocking file: %v", err)
		}
		loop := newCanonicalMutationTestLoop(t, filepath.Join(root, ".noodle"))
		loop.runtimeDir = blockedPath
		result := loop.emitEventChecked(ingest.EventModeChanged, map[string]any{
			"mode": string(state.RunModeManual),
		})
		if result.Failure == nil || result.Failure.Kind != MutationFailurePersistence {
			t.Fatalf("persistence result = %+v", result)
		}
		if got := loop.canonical.Mode; got == state.RunModeManual {
			t.Fatalf("failed snapshot write changed in-memory canonical mode to %q", got)
		}
		if len(loop.appliedMutations) != 0 {
			t.Fatalf("failed snapshot write committed registry: %+v", loop.appliedMutations)
		}
	})

	t.Run("projection regeneration", func(t *testing.T) {
		loop := newCanonicalMutationTestLoop(t, filepath.Join(t.TempDir(), ".noodle"))
		executor := loop.canonicalMutationExecutor()
		executor.testHooks.writeProjection = func() error { return errors.New("injected projection failure") }

		result := loop.emitEventChecked(ingest.EventModeChanged, map[string]any{
			"mode": string(state.RunModeManual),
		})
		if result.Outcome != MutationApplied || result.Projection != ProjectionFailed || result.ProjectionError == nil {
			t.Fatalf("projection failure result = %+v", result)
		}
		if result.Failure != nil || result.Err() == nil {
			t.Fatalf("caller cannot distinguish applied state from failed projection: %+v", result)
		}
		if got := loop.canonical.Mode; got != state.RunModeManual || len(loop.appliedMutations) != 1 {
			t.Fatalf("projection failure rolled back durable mutation: mode=%q registry=%+v", got, loop.appliedMutations)
		}

		executor.testHooks.writeProjection = nil
		if err := executor.EnsureProjection(); err != nil {
			t.Fatalf("retry projection before next cycle dispatch: %v", err)
		}
		if loop.projectionDirty {
			t.Fatal("successful projection retry left projection dirty")
		}
	})
}

func TestCanonicalMutationExecutorValidatesMutationEnvelope(t *testing.T) {
	loop := newCanonicalMutationTestLoop(t, filepath.Join(t.TempDir(), ".noodle"))
	base, err := NewCanonicalMutation(
		"validation-test",
		ingest.EventModeChanged,
		map[string]any{"mode": string(state.RunModeManual)},
		"",
		"",
	)
	if err != nil {
		t.Fatalf("build mutation: %v", err)
	}

	tests := []struct {
		name   string
		mutate func(*CanonicalMutation)
	}{
		{
			name: "unknown event type",
			mutate: func(mutation *CanonicalMutation) {
				mutation.EventType = "unknown_event"
			},
		},
		{
			name: "payload digest mismatch",
			mutate: func(mutation *CanonicalMutation) {
				mutation.PayloadDigest = "wrong"
			},
		},
		{
			name: "immutable identity mismatch",
			mutate: func(mutation *CanonicalMutation) {
				mutation.Payload = []byte(`{"order_id":"order-b","mode":"manual"}`)
				mutation.PayloadDigest = payloadDigest(mutation.Payload)
				mutation.OrderID = "order-a"
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			mutation := base
			mutation.Payload = append([]byte(nil), base.Payload...)
			test.mutate(&mutation)
			result := loop.canonicalMutationExecutor().Apply(mutation)
			if result.Failure == nil || result.Failure.Kind != MutationFailureValidation {
				t.Fatalf("validation result = %+v", result)
			}
			if len(loop.appliedMutations) != 0 {
				t.Fatalf("invalid envelope was recorded: %+v", loop.appliedMutations)
			}
		})
	}

	legacyOptionalIdentity := newCanonicalMutationTestLoop(t, filepath.Join(t.TempDir(), ".noodle"))
	result := legacyOptionalIdentity.emitEventChecked(ingest.EventModeChanged, map[string]any{
		"mode":       string(state.RunModeManual),
		"attempt_id": "",
	})
	if result.Outcome != MutationApplied || result.Err() != nil {
		t.Fatalf("empty optional attempt identity should remain absent: result=%+v err=%v", result, result.Err())
	}
}

func TestLoadCanonicalSnapshotRejectsCorruptAppliedMutationRegistry(t *testing.T) {
	loop := newCanonicalMutationTestLoop(t, filepath.Join(t.TempDir(), ".noodle"))
	snapshot := reducer.DurableSnapshot{
		State: loop.canonical,
		AppliedMutations: reducer.AppliedMutationRegistry{
			"not-a-hash": {MutationID: "not-a-hash", MutationType: string(ingest.EventModeChanged)},
		},
	}
	if err := reducer.WriteSnapshotAtomic(loop.canonicalSnapshotPath(), snapshot); err != nil {
		t.Fatalf("write corrupt snapshot: %v", err)
	}

	loaded, err := loop.loadCanonicalSnapshot()
	if err == nil || loaded {
		t.Fatalf("corrupt registry loaded: loaded=%v err=%v", loaded, err)
	}
	if got := loop.canonical.Mode; got != state.RunModeAuto {
		t.Fatalf("corrupt snapshot changed canonical state to %q", got)
	}
}

func TestCanonicalMutationExecutorSerializesConcurrentCallers(t *testing.T) {
	const count = 12
	loop := newCanonicalMutationTestLoop(t, filepath.Join(t.TempDir(), ".noodle"))
	results := make(chan MutationResult, count)
	var wait sync.WaitGroup
	for i := 0; i < count; i++ {
		wait.Add(1)
		go func(i int) {
			defer wait.Done()
			mode := state.RunModeManual
			if i%2 == 0 {
				mode = state.RunModeAuto
			}
			results <- loop.emitEventChecked(ingest.EventModeChanged, map[string]any{"mode": string(mode)})
		}(i)
	}
	wait.Wait()
	close(results)
	for result := range results {
		if result.Outcome != MutationApplied || result.Err() != nil {
			t.Fatalf("concurrent mutation result = %+v, err=%v", result, result.Err())
		}
	}
	if got := len(loop.appliedMutations); got != count {
		t.Fatalf("registry count = %d, want %d", got, count)
	}
	if got := loop.eventCounter.Load(); got != count {
		t.Fatalf("event counter = %d, want %d", got, count)
	}
}

func TestCanonicalMutationOwnershipBoundaryAndWriterInventory(t *testing.T) {
	loopDir := filepath.Dir(mustCurrentFile(t))
	files, err := filepath.Glob(filepath.Join(loopDir, "*.go"))
	if err != nil {
		t.Fatalf("list loop source: %v", err)
	}
	allowedStateAssignment := map[string]bool{
		"canonical_checkpoint.go": true,
		"loop.go":                 true,
		"state_orders.go":         true,
		"canonical_mutation.go":   true,
	}
	for _, path := range files {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read %s: %v", path, err)
		}
		name := filepath.Base(path)
		source := string(data)
		if strings.Contains(source, "reducer.Reduce(") && name != "canonical_mutation.go" {
			t.Errorf("reducer application escaped the executor in %s", name)
		}
		if strings.Contains(source, "reducer.WriteSnapshotAtomic(") && name != "canonical_mutation.go" {
			t.Errorf("snapshot writes escaped the executor in %s", name)
		}
		if strings.Contains(source, ".canonical =") && !allowedStateAssignment[name] {
			t.Errorf("canonical state assignment outside executor/bootstrap in %s", name)
		}
		if strings.Contains(source, "func (l *Loop) emitEvent(") {
			t.Errorf("unchecked canonical emission remains in %s", name)
		}
	}

	inventory := []struct {
		concern string
		phase   string
		symbols []string
	}{
		{"dispatch-time routing and role assignment", "phase-02", []string{"ensureOrderStageModelAssignment", "controlSetModelAssignment"}},
		{"stale-dispatch reconciliation", "phase-14", []string{"reconcileStaleDispatchStages"}},
		{"pending-review reconciliation", "phase-13", []string{"reconcilePendingReview"}},
		{"schedule recovery and bootstrap", "phase-14", []string{"ensureScheduleOrderPresent", "bootstrapScheduleIfEmpty"}},
		{"completion cleanup and failure metadata", "phase-14", []string{"advanceAndPersist", "writeStageFailureMetadata"}},
		{"order promotion, amendment, and replacement", "phase-03", []string{"handlePromotionResult", "writeOrdersState", "controlEnqueue"}},
		{"merge reconciliation", "phase-12", []string{"reconcileMergingStages", "drainMergeResults"}},
		{"control paths", "phase-13", []string{"controlAdvance", "controlMode", "controlMerge"}},
		{"legacy reverse-sync remnants", "phase-03", []string{"syncCanonicalStateFromOrders", "mirrorLegacyOrderFromCanonical"}},
	}
	allSource := make([]byte, 0)
	for _, path := range files {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read %s: %v", path, err)
		}
		allSource = append(allSource, data...)
	}
	for _, entry := range inventory {
		if entry.phase == "" || len(entry.symbols) == 0 {
			t.Errorf("writer inventory entry is incomplete: %+v", entry)
		}
		for _, symbol := range entry.symbols {
			if !strings.Contains(string(allSource), symbol) {
				t.Errorf("writer inventory for %s references missing symbol %s", entry.concern, symbol)
			}
		}
	}
}

func newCanonicalMutationTestLoop(t *testing.T, runtimeDir string) *Loop {
	t.Helper()
	if err := os.MkdirAll(runtimeDir, 0o755); err != nil {
		t.Fatalf("create runtime directory: %v", err)
	}
	loop := &Loop{
		runtimeDir: runtimeDir,
		deps: Dependencies{
			Now: func() time.Time { return time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC) },
		},
		logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
		canonical: state.State{
			Orders:         map[string]state.OrderNode{},
			PendingReviews: map[string]state.PendingReviewNode{},
			Mode:           state.RunModeAuto,
			SchemaVersion:  statever.Current,
			LastEventID:    "0",
		},
		canonicalLoaded:  true,
		effectLedger:     reducer.NewEffectLedger(),
		appliedMutations: reducer.AppliedMutationRegistry{},
	}
	loop.canonicalMutationExecutor()
	return loop
}

func requireInjectedCrash(t *testing.T, action func()) {
	t.Helper()
	crashed := false
	func() {
		defer func() {
			if recover() != nil {
				crashed = true
			}
		}()
		action()
	}()
	if !crashed {
		t.Fatal("expected injected crash")
	}
}

func mustCurrentFile(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("resolve test source path")
	}
	return file
}
