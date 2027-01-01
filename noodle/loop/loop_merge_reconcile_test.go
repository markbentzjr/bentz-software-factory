package loop

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/poteto/noodle/adapter"
	"github.com/poteto/noodle/config"
	"github.com/poteto/noodle/internal/ingest"
	"github.com/poteto/noodle/internal/reducer"
	"github.com/poteto/noodle/internal/state"
	"github.com/poteto/noodle/internal/statever"
	"github.com/poteto/noodle/mise"
	loopruntime "github.com/poteto/noodle/runtime"
	"github.com/poteto/noodle/worktree"
)

func TestMergeCookWorktreeUsesRemoteBranchSyncResult(t *testing.T) {
	projectDir := t.TempDir()
	initGitRepoForTest(t, projectDir)
	runGitInRepo(t, projectDir, "update-ref", "refs/remotes/origin/noodle/session-a", "HEAD")
	runtimeDir := filepath.Join(projectDir, ".noodle")
	sessionID := "session-a"
	sessionPath := filepath.Join(runtimeDir, "sessions", sessionID)
	if err := os.MkdirAll(sessionPath, 0o755); err != nil {
		t.Fatalf("mkdir session path: %v", err)
	}
	if err := os.WriteFile(
		filepath.Join(sessionPath, "spawn.json"),
		[]byte(`{"sync":{"type":"branch","branch":"noodle/session-a"}}`),
		0o644,
	); err != nil {
		t.Fatalf("write spawn metadata: %v", err)
	}

	wt := &fakeWorktree{}
	l := New(projectDir, "noodle", config.DefaultConfig(), Dependencies{
		Runtimes: map[string]loopruntime.Runtime{"process": newMockRuntime()},
		Worktree: wt,
		Adapter:  &fakeAdapterRunner{},
		Mise:     &fakeMise{},
		Monitor:  fakeMonitor{},
		Registry: testLoopRegistry(),
		Now:      time.Now,
	})

	cook := &cookHandle{
		cookIdentity: cookIdentity{orderID: "42", stage: Stage{TaskKey: "execute", Skill: "execute", Provider: "claude", Model: "claude-sonnet-4-6"}},
		session:      &mockSession{id: sessionID, status: "completed", done: make(chan struct{})},
		worktreeName: "42",
	}
	if err := l.mergeCookWorktree(context.Background(), cook); err != nil {
		t.Fatalf("mergeCookWorktree: %v", err)
	}
	if len(wt.remoteMerged) != 1 || wt.remoteMerged[0] != "noodle/session-a" {
		t.Fatalf("unexpected remote merges: %#v", wt.remoteMerged)
	}
	if len(wt.remoteMergeHeads) != 1 || wt.remoteMergeHeads[0] == "" {
		t.Fatalf("remote merge did not pin an exact head: %#v", wt.remoteMergeHeads)
	}
	if len(wt.merged) != 0 {
		t.Fatalf("expected no local merge, got %#v", wt.merged)
	}
}

func TestMergeCookWorktreeRemoteRequiresExactHead(t *testing.T) {
	projectDir := t.TempDir()
	runtimeDir := filepath.Join(projectDir, ".noodle")
	sessionID := "session-unpinned"
	sessionPath := filepath.Join(runtimeDir, "sessions", sessionID)
	if err := os.MkdirAll(sessionPath, 0o755); err != nil {
		t.Fatalf("mkdir session path: %v", err)
	}
	if err := os.WriteFile(
		filepath.Join(sessionPath, "spawn.json"),
		[]byte(`{"sync":{"type":"branch","branch":"noodle/session-unpinned"}}`),
		0o644,
	); err != nil {
		t.Fatalf("write spawn metadata: %v", err)
	}

	wt := &fakeWorktree{}
	l := New(projectDir, "noodle", config.DefaultConfig(), Dependencies{
		Runtimes: map[string]loopruntime.Runtime{"process": newMockRuntime()},
		Worktree: wt,
		Adapter:  &fakeAdapterRunner{},
		Mise:     &fakeMise{},
		Monitor:  fakeMonitor{},
		Registry: testLoopRegistry(),
		Now:      time.Now,
	})
	cook := &cookHandle{
		cookIdentity: cookIdentity{orderID: "42", stage: Stage{TaskKey: "execute", Skill: "execute", Provider: "claude", Model: "claude-sonnet-4-6"}},
		session:      &mockSession{id: sessionID, status: "completed", done: make(chan struct{})},
		worktreeName: "42",
	}
	if err := l.mergeCookWorktree(context.Background(), cook); err == nil {
		t.Fatal("remote merge without an exact head was not rejected")
	}
	if len(wt.remoteMerged) != 0 {
		t.Fatalf("unpinned remote merge was attempted: %#v", wt.remoteMerged)
	}
}

func TestRequeuedRemoteMergeRetainsRemoteIdentity(t *testing.T) {
	projectDir := t.TempDir()
	runtimeDir := filepath.Join(projectDir, ".noodle")
	if err := os.MkdirAll(runtimeDir, 0o755); err != nil {
		t.Fatalf("mkdir runtime: %v", err)
	}
	ordersPath := filepath.Join(runtimeDir, "orders.json")
	orders := OrdersFile{Orders: []Order{testOrder("order-remote", "execute", "execute", "claude", "claude-opus-4-6")}}
	if err := writeOrdersAtomic(ordersPath, orders); err != nil {
		t.Fatalf("write orders: %v", err)
	}

	wt := &fakeWorktree{}
	l := New(projectDir, "noodle", config.DefaultConfig(), Dependencies{
		Runtimes:   map[string]loopruntime.Runtime{"process": newMockRuntime()},
		Worktree:   wt,
		Adapter:    &fakeAdapterRunner{},
		Mise:       &fakeMise{},
		Monitor:    fakeMonitor{},
		Registry:   testLoopRegistry(),
		Now:        time.Now,
		OrdersFile: ordersPath,
	})
	l.mergeQueue.Close()
	l.mergeQueue = nil
	l.canonicalLoaded = true
	l.syncCanonicalOrderFromLegacy(orders.Orders[0])
	stage := l.canonical.Orders["order-remote"].Stages[0]
	stage.Status = state.StageMerging
	remoteHead := strings.Repeat("a", 40)
	stage.Merge = &state.MergeRecoveryNode{
		WorktreeName: "order-remote-0-execute",
		Mode:         "remote",
		Branch:       "noodle/remote-branch",
		RemoteHead:   remoteHead,
	}
	order := l.canonical.Orders["order-remote"]
	order.Stages[0] = stage
	l.canonical.Orders["order-remote"] = order

	md := mergeRecoveryStage{
		orderID:     "order-remote",
		stage:       stage,
		checkBranch: "noodle/remote-branch",
	}
	if err := l.requeueStaleMerge(md); err != nil {
		t.Fatalf("requeueStaleMerge: %v", err)
	}
	if len(wt.remoteMerged) != 1 || wt.remoteMerged[0] != "noodle/remote-branch" {
		t.Fatalf("requeued remote merge did not use remote branch: remote=%#v local=%#v", wt.remoteMerged, wt.merged)
	}
	if len(wt.merged) != 0 {
		t.Fatalf("requeued remote merge used local worktree: %#v", wt.merged)
	}
	if len(wt.remoteMergeHeads) != 1 || wt.remoteMergeHeads[0] != remoteHead {
		t.Fatalf("requeued remote merge heads = %#v, want [%s]", wt.remoteMergeHeads, remoteHead)
	}
}

func TestMergeCookWorktreeFallsBackToLocalMerge(t *testing.T) {
	projectDir := t.TempDir()
	runtimeDir := filepath.Join(projectDir, ".noodle")
	if err := os.MkdirAll(runtimeDir, 0o755); err != nil {
		t.Fatalf("mkdir runtime: %v", err)
	}

	wt := &fakeWorktree{}
	l := New(projectDir, "noodle", config.DefaultConfig(), Dependencies{
		Runtimes: map[string]loopruntime.Runtime{"process": newMockRuntime()},
		Worktree: wt,
		Adapter:  &fakeAdapterRunner{},
		Mise:     &fakeMise{},
		Monitor:  fakeMonitor{},
		Registry: testLoopRegistry(),
		Now:      time.Now,
	})

	cook := &cookHandle{
		cookIdentity: cookIdentity{orderID: "42", stage: Stage{TaskKey: "execute", Skill: "execute", Provider: "claude", Model: "claude-sonnet-4-6"}},
		session:      &mockSession{id: "", status: "completed", done: make(chan struct{})},
		worktreeName: "42",
	}
	if err := l.mergeCookWorktree(context.Background(), cook); err != nil {
		t.Fatalf("mergeCookWorktree: %v", err)
	}
	if len(wt.merged) != 1 || wt.merged[0] != "42" {
		t.Fatalf("unexpected local merges: %#v", wt.merged)
	}
	if len(wt.remoteMerged) != 0 {
		t.Fatalf("expected no remote merge, got %#v", wt.remoteMerged)
	}
}

func TestCycleMergeConflictMarksFailedAndSkips(t *testing.T) {
	projectDir := t.TempDir()
	runtimeDir := filepath.Join(projectDir, ".noodle")
	if err := os.MkdirAll(runtimeDir, 0o755); err != nil {
		t.Fatalf("mkdir runtime: %v", err)
	}
	initGitRepoForTest(t, projectDir)
	runGitInRepo(t, projectDir, "update-ref", "refs/remotes/origin/noodle/session-a", "HEAD")
	orders := OrdersFile{Orders: []Order{testOrder("42", "execute", "execute", "claude", "claude-sonnet-4-6")}}
	ordersPath := filepath.Join(runtimeDir, "orders.json")
	if err := writeOrdersAtomic(ordersPath, orders); err != nil {
		t.Fatalf("write orders: %v", err)
	}

	briefWithPlans := mise.Brief{Backlog: []adapter.BacklogItem{{ID: "42", Title: "test", Status: "open"}}}
	rt := newMockRuntime()
	wt := &fakeWorktree{
		remoteMergeErr: &worktree.MergeConflictError{Branch: "origin/noodle/session-a"},
	}
	cfg := config.DefaultConfig()
	cfg.Mode = "auto"
	l := New(projectDir, "noodle", cfg, Dependencies{
		Runtimes: map[string]loopruntime.Runtime{"process": rt},
		Worktree: wt,
		Adapter:  &fakeAdapterRunner{},
		Mise:     &fakeMise{brief: briefWithPlans},
		Monitor:  fakeMonitor{},
		Registry: testLoopRegistry(),
		Now:      time.Now,
	})
	if err := l.Cycle(context.Background()); err != nil {
		t.Fatalf("spawn cycle: %v", err)
	}
	if len(rt.sessions) != 1 {
		t.Fatalf("sessions = %d", len(rt.sessions))
	}

	sessionID := rt.sessions[0].id
	sessionPath := filepath.Join(runtimeDir, "sessions", sessionID)
	if err := os.MkdirAll(sessionPath, 0o755); err != nil {
		t.Fatalf("mkdir session path: %v", err)
	}
	if err := os.WriteFile(
		filepath.Join(sessionPath, "spawn.json"),
		[]byte(`{"sync":{"type":"branch","branch":"noodle/session-a"}}`),
		0o644,
	); err != nil {
		t.Fatalf("write spawn metadata: %v", err)
	}

	rt.sessions[0].complete("completed")

	if err := l.Cycle(context.Background()); err != nil {
		t.Fatalf("completion cycle: %v", err)
	}
	// Merge conflicts now park for pending review instead of marking failed.
	if _, ok := l.cooks.pendingReview["42"]; !ok {
		t.Fatal("expected target to be parked for pending review after merge conflict")
	}
	pending := l.cooks.pendingReview["42"]
	if !strings.Contains(pending.reason, "merge conflict") {
		t.Fatalf("pending review reason = %q, want 'merge conflict'", pending.reason)
	}

	updated, err := readOrders(ordersPath)
	if err != nil {
		t.Fatalf("read orders after conflict: %v", err)
	}
	stage := updated.Orders[0].Stages[0]
	if got := extraString(stage.Extra, failureKindExtraKey); got != string(worktree.MergeFailureKindConflict) {
		t.Fatalf("failure kind = %q, want %q", got, worktree.MergeFailureKindConflict)
	}
	var preservation worktreePreservation
	if err := json.Unmarshal(stage.Extra[worktreePreservationExtraKey], &preservation); err != nil {
		t.Fatalf("decode conflict preservation metadata: %v", err)
	}
	if preservation.OrderID != "42" || preservation.StageIndex != 0 || preservation.Branch == "" || preservation.WorktreePath == "" {
		t.Fatalf("incomplete conflict preservation metadata: %#v", preservation)
	}
}

func TestAutoMergeWithLocalChanges(t *testing.T) {
	projectDir := t.TempDir()
	runtimeDir := filepath.Join(projectDir, ".noodle")
	if err := os.MkdirAll(runtimeDir, 0o755); err != nil {
		t.Fatalf("mkdir runtime: %v", err)
	}
	// fakeWorktree defaults to HasUnmergedCommits=true, triggering merge
	orders := OrdersFile{Orders: []Order{testOrder("42", "execute", "execute", "claude", "claude-opus-4-6")}}
	ordersPath := filepath.Join(runtimeDir, "orders.json")
	if err := writeOrdersAtomic(ordersPath, orders); err != nil {
		t.Fatalf("write orders: %v", err)
	}

	cfg := config.DefaultConfig()
	cfg.Mode = "auto"

	rt := newMockRuntime()
	wt := &fakeWorktree{}
	ar := &fakeAdapterRunner{}
	briefWithPlans := mise.Brief{Backlog: []adapter.BacklogItem{{ID: "1", Title: "test", Status: "open"}}}
	l := New(projectDir, "noodle", cfg, Dependencies{
		Runtimes: map[string]loopruntime.Runtime{"process": rt},
		Worktree: wt,
		Adapter:  ar,
		Mise:     &fakeMise{brief: briefWithPlans},
		Monitor:  fakeMonitor{},
		Registry: testLoopRegistry(),
		Now:      time.Now,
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
		t.Fatalf("worktree merges = %d, want 1 (auto-merge)", len(wt.merged))
	}
	if len(l.cooks.pendingReview) != 0 {
		t.Fatalf("pendingReview should be empty, got %d item(s)", len(l.cooks.pendingReview))
	}
}

func TestSupervisedMergeWithLocalChangesParksPendingReview(t *testing.T) {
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
	cfg.Mode = "supervised"

	rt := newMockRuntime()
	wt := &fakeWorktree{}
	briefWithPlans := mise.Brief{Backlog: []adapter.BacklogItem{{ID: "1", Title: "test", Status: "open"}}}
	l := New(projectDir, "noodle", cfg, Dependencies{
		Runtimes:   map[string]loopruntime.Runtime{"process": rt},
		Worktree:   wt,
		Adapter:    &fakeAdapterRunner{},
		Mise:       &fakeMise{brief: briefWithPlans},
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
	if len(wt.merged) != 0 {
		t.Fatalf("worktree merges = %d, want 0 (supervised mode requires review)", len(wt.merged))
	}
	pending, ok := l.cooks.pendingReview["42"]
	if !ok {
		t.Fatal("expected order 42 in pending review")
	}
	if pending.reason != "supervised mode requires merge approval" {
		t.Fatalf("pending review reason = %q, want %q", pending.reason, "supervised mode requires merge approval")
	}

	updatedOrders, err := readOrders(ordersPath)
	if err != nil {
		t.Fatalf("read orders: %v", err)
	}
	if len(updatedOrders.Orders) != 1 {
		t.Fatalf("orders count = %d, want 1", len(updatedOrders.Orders))
	}
	if updatedOrders.Orders[0].Stages[0].Status != StageStatusActive {
		t.Fatalf("stage status = %q, want %q", updatedOrders.Orders[0].Stages[0].Status, StageStatusActive)
	}
}

func TestAutoAdvanceWithoutChanges(t *testing.T) {
	projectDir := t.TempDir()
	runtimeDir := filepath.Join(projectDir, ".noodle")
	if err := os.MkdirAll(runtimeDir, 0o755); err != nil {
		t.Fatalf("mkdir runtime: %v", err)
	}
	// In auto mode, stages without local or remote changes advance without merge.
	orders := OrdersFile{Orders: []Order{testOrder("42", "review", "review", "claude", "claude-opus-4-6")}}
	ordersPath := filepath.Join(runtimeDir, "orders.json")
	if err := writeOrdersAtomic(ordersPath, orders); err != nil {
		t.Fatalf("write orders: %v", err)
	}

	cfg := config.DefaultConfig()
	cfg.Mode = "auto"

	rt := newMockRuntime()
	wt := &fakeWorktree{
		hasUnmergedCommits: map[string]bool{
			"42-0-review": false,
		},
	}
	briefWithPlans := mise.Brief{Backlog: []adapter.BacklogItem{{ID: "1", Title: "test", Status: "open"}}}
	l := New(projectDir, "noodle", cfg, Dependencies{
		Runtimes:   map[string]loopruntime.Runtime{"process": rt},
		Worktree:   wt,
		Adapter:    &fakeAdapterRunner{},
		Mise:       &fakeMise{brief: briefWithPlans},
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
	if len(wt.merged) != 0 {
		t.Fatalf("worktree merges = %d, want 0 (no changes)", len(wt.merged))
	}
	// In auto mode, stages without changes advance without parking.
	if len(l.cooks.pendingReview) != 0 {
		t.Fatalf("pendingReview = %d, want 0 (auto mode advances stages without changes)", len(l.cooks.pendingReview))
	}
	// Verify the order was removed from orders.json after completion.
	updatedOrders, err := readOrders(ordersPath)
	if err != nil {
		t.Fatalf("read orders: %v", err)
	}
	for _, order := range updatedOrders.Orders {
		if order.ID == "42" {
			t.Fatal("order 42 should have been removed after non-mergeable stage completion")
		}
	}
}

func TestAutoMergeWithRemoteSyncResult(t *testing.T) {
	projectDir := t.TempDir()
	runtimeDir := filepath.Join(projectDir, ".noodle")
	if err := os.MkdirAll(runtimeDir, 0o755); err != nil {
		t.Fatalf("mkdir runtime: %v", err)
	}
	initGitRepoForTest(t, projectDir)
	runGitInRepo(t, projectDir, "update-ref", "refs/remotes/origin/noodle/session-a", "HEAD")
	orders := OrdersFile{Orders: []Order{testOrder("42", "execute", "execute", "claude", "claude-opus-4-6")}}
	ordersPath := filepath.Join(runtimeDir, "orders.json")
	if err := writeOrdersAtomic(ordersPath, orders); err != nil {
		t.Fatalf("write orders: %v", err)
	}

	cfg := config.DefaultConfig()
	cfg.Mode = "auto"

	rt := newMockRuntime()
	wt := &fakeWorktree{
		hasUnmergedCommits: map[string]bool{
			"42-0-execute": false,
		},
	}
	briefWithPlans := mise.Brief{Backlog: []adapter.BacklogItem{{ID: "1", Title: "test", Status: "open"}}}
	l := New(projectDir, "noodle", cfg, Dependencies{
		Runtimes:   map[string]loopruntime.Runtime{"process": rt},
		Worktree:   wt,
		Adapter:    &fakeAdapterRunner{},
		Mise:       &fakeMise{brief: briefWithPlans},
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

	sessionID := rt.sessions[0].id
	sessionPath := filepath.Join(runtimeDir, "sessions", sessionID)
	if err := os.MkdirAll(sessionPath, 0o755); err != nil {
		t.Fatalf("mkdir session path: %v", err)
	}
	if err := os.WriteFile(
		filepath.Join(sessionPath, "spawn.json"),
		[]byte(`{"sync":{"type":"branch","branch":"noodle/session-a"}}`),
		0o644,
	); err != nil {
		t.Fatalf("write spawn metadata: %v", err)
	}

	rt.sessions[0].complete("completed")

	if err := l.Cycle(context.Background()); err != nil {
		t.Fatalf("completion cycle: %v", err)
	}
	if len(wt.remoteMerged) != 1 || wt.remoteMerged[0] != "noodle/session-a" {
		t.Fatalf("remote merges = %#v, want [noodle/session-a]", wt.remoteMerged)
	}
	if len(wt.merged) != 0 {
		t.Fatalf("worktree merges = %d, want 0 (remote merge path)", len(wt.merged))
	}
}

func TestStageCompletedPersistsCanonicalMergeRecovery(t *testing.T) {
	projectDir := t.TempDir()
	runtimeDir := filepath.Join(projectDir, ".noodle")
	if err := os.MkdirAll(runtimeDir, 0o755); err != nil {
		t.Fatalf("mkdir runtime: %v", err)
	}
	ordersPath := filepath.Join(runtimeDir, "orders.json")
	orders := OrdersFile{Orders: []Order{testOrder("order-1", "execute", "execute", "claude", "claude-opus-4-6")}}
	if err := writeOrdersAtomic(ordersPath, orders); err != nil {
		t.Fatalf("write orders: %v", err)
	}

	l := New(projectDir, "noodle", config.DefaultConfig(), Dependencies{
		Runtimes:   map[string]loopruntime.Runtime{"process": newMockRuntime()},
		Worktree:   &fakeWorktree{},
		Adapter:    &fakeAdapterRunner{},
		Mise:       &fakeMise{},
		Monitor:    fakeMonitor{},
		Registry:   testLoopRegistry(),
		Now:        time.Now,
		OrdersFile: ordersPath,
	})
	l.canonical = state.State{
		Orders:         map[string]state.OrderNode{},
		PendingReviews: map[string]state.PendingReviewNode{},
		Mode:           state.RunModeAuto,
		SchemaVersion:  statever.Current,
	}
	l.canonicalLoaded = true
	l.syncCanonicalOrderFromLegacy(orders.Orders[0])

	cook := &cookHandle{
		cookIdentity: cookIdentity{orderID: "order-1", stageIndex: 0},
		worktreeName: "order-1-0-execute",
		session:      &adoptedSession{id: "sess-1", status: "completed"},
	}

	if result := l.emitEventChecked(ingest.EventStageCompleted, l.mergeLifecyclePayload(cook, true)); result.Err() != nil {
		t.Fatalf("emit stage_completed: %v", result.Err())
	}

	stage := l.canonical.Orders["order-1"].Stages[0]
	if stage.Status != state.StageMerging {
		t.Fatalf("status = %q, want %q", stage.Status, state.StageMerging)
	}
	if stage.Merge == nil {
		t.Fatal("expected canonical merge recovery")
	}
	if stage.Merge.WorktreeName != "order-1-0-execute" {
		t.Fatalf("merge worktree = %q, want %q", stage.Merge.WorktreeName, "order-1-0-execute")
	}
	if stage.Merge.Mode != "local" {
		t.Fatalf("merge mode = %q, want %q", stage.Merge.Mode, "local")
	}
	snapshot, err := reducer.ReadSnapshot(l.canonicalSnapshotPath())
	if err != nil {
		t.Fatalf("read snapshot: %v", err)
	}
	snapStage := snapshot.State.Orders["order-1"].Stages[0]
	if snapStage.Merge == nil || snapStage.Merge.WorktreeName != "order-1-0-execute" {
		t.Fatalf("snapshot merge recovery = %#v", snapStage.Merge)
	}
}

func TestStageCompletedPersistsRemoteMergeRecovery(t *testing.T) {
	projectDir := t.TempDir()
	runtimeDir := filepath.Join(projectDir, ".noodle")
	if err := os.MkdirAll(runtimeDir, 0o755); err != nil {
		t.Fatalf("mkdir runtime: %v", err)
	}
	initGitRepoForTest(t, projectDir)
	runGitInRepo(t, projectDir, "update-ref", "refs/remotes/origin/noodle/remote-branch", "HEAD")
	remoteHead := strings.TrimSpace(gitOutputForLoopTest(t, projectDir, "rev-parse", "HEAD"))
	ordersPath := filepath.Join(runtimeDir, "orders.json")
	orders := OrdersFile{Orders: []Order{testOrder("order-r", "execute", "execute", "claude", "claude-opus-4-6")}}
	if err := writeOrdersAtomic(ordersPath, orders); err != nil {
		t.Fatalf("write orders: %v", err)
	}

	l := New(projectDir, "noodle", config.DefaultConfig(), Dependencies{
		Runtimes:   map[string]loopruntime.Runtime{"process": newMockRuntime()},
		Worktree:   &fakeWorktree{},
		Adapter:    &fakeAdapterRunner{},
		Mise:       &fakeMise{},
		Monitor:    fakeMonitor{},
		Registry:   testLoopRegistry(),
		Now:        time.Now,
		OrdersFile: ordersPath,
	})
	l.canonical = state.State{
		Orders:         map[string]state.OrderNode{},
		PendingReviews: map[string]state.PendingReviewNode{},
		Mode:           state.RunModeAuto,
		SchemaVersion:  statever.Current,
	}
	l.canonicalLoaded = true
	l.syncCanonicalOrderFromLegacy(orders.Orders[0])

	cook := &cookHandle{
		cookIdentity: cookIdentity{orderID: "order-r", stageIndex: 0},
		worktreeName: "order-r-0-execute",
		session:      &adoptedSession{id: "sess-r", status: "completed"},
	}
	sessionPath := filepath.Join(runtimeDir, "sessions", "sess-r")
	if err := os.MkdirAll(sessionPath, 0o755); err != nil {
		t.Fatalf("mkdir session path: %v", err)
	}
	if err := os.WriteFile(
		filepath.Join(sessionPath, "spawn.json"),
		[]byte(`{"sync":{"type":"branch","branch":"noodle/remote-branch"}}`),
		0o644,
	); err != nil {
		t.Fatalf("write spawn metadata: %v", err)
	}

	if result := l.emitEventChecked(ingest.EventStageCompleted, l.mergeLifecyclePayload(cook, true)); result.Err() != nil {
		t.Fatalf("emit stage_completed: %v", result.Err())
	}

	stage := l.canonical.Orders["order-r"].Stages[0]
	if stage.Merge == nil {
		t.Fatal("expected canonical merge recovery")
	}
	if stage.Merge.Mode != "remote" {
		t.Fatalf("merge mode = %q, want %q", stage.Merge.Mode, "remote")
	}
	if stage.Merge.Branch != "noodle/remote-branch" {
		t.Fatalf("merge branch = %q, want %q", stage.Merge.Branch, "noodle/remote-branch")
	}
	if stage.Merge.RemoteHead != remoteHead {
		t.Fatalf("merge remote head = %q, want %q", stage.Merge.RemoteHead, remoteHead)
	}
}

func TestHandleAlreadyMergedStagePreservesTaskKeyInStageCompletedEvent(t *testing.T) {
	projectDir := t.TempDir()
	runtimeDir := filepath.Join(projectDir, ".noodle")
	if err := os.MkdirAll(runtimeDir, 0o755); err != nil {
		t.Fatalf("mkdir runtime: %v", err)
	}
	ordersPath := filepath.Join(runtimeDir, "orders.json")
	orders := OrdersFile{Orders: []Order{{
		ID:     "order-taskkey",
		Title:  "task key recovery",
		Status: OrderStatusActive,
		Stages: []Stage{{
			TaskKey: "review",
			Skill:   "execute",
			Runtime: "process",
			Status:  StageStatusMerging,
		}},
	}}}
	if err := writeOrdersAtomic(ordersPath, orders); err != nil {
		t.Fatalf("write orders: %v", err)
	}

	l := New(projectDir, "noodle", config.DefaultConfig(), Dependencies{
		Runtimes:   map[string]loopruntime.Runtime{"process": newMockRuntime()},
		Worktree:   &fakeWorktree{},
		Adapter:    &fakeAdapterRunner{},
		Mise:       &fakeMise{},
		Monitor:    fakeMonitor{},
		Registry:   testLoopRegistry(),
		Now:        time.Now,
		OrdersFile: ordersPath,
	})
	l.canonical = state.State{
		Orders: map[string]state.OrderNode{
			"order-taskkey": {
				OrderID: "order-taskkey",
				Status:  state.OrderActive,
				Stages: []state.StageNode{{
					StageIndex: 0,
					TaskKey:    "review",
					Skill:      "execute",
					Runtime:    "process",
					Status:     state.StageMerging,
					Merge: &state.MergeRecoveryNode{
						WorktreeName: "order-taskkey-0-review",
						Mode:         "local",
					},
				}},
			},
		},
		PendingReviews: map[string]state.PendingReviewNode{},
		Mode:           state.RunModeAuto,
		SchemaVersion:  statever.Current,
	}
	l.canonicalLoaded = true

	md := mergeRecoveryStage{
		orderID:     "order-taskkey",
		stage:       l.canonical.Orders["order-taskkey"].Stages[0],
		checkBranch: "order-taskkey-0-review",
	}
	if err := l.handleAlreadyMergedStage(md); err != nil {
		t.Fatalf("handleAlreadyMergedStage: %v", err)
	}

	events := readNDJSON(t, filepath.Join(runtimeDir, "loop-events.ndjson"))
	completed := findEvents(events, LoopEventStageCompleted)
	if len(completed) != 1 {
		t.Fatalf("stage.completed events = %d, want 1", len(completed))
	}
	var payload StageCompletedPayload
	if err := json.Unmarshal(completed[0].Payload, &payload); err != nil {
		t.Fatalf("unmarshal payload: %v", err)
	}
	if payload.TaskKey != "review" {
		t.Fatalf("payload task_key = %q, want %q", payload.TaskKey, "review")
	}
}

func TestReconcileMergingStagesMissingMetadataFails(t *testing.T) {
	projectDir := t.TempDir()
	runtimeDir := filepath.Join(projectDir, ".noodle")
	if err := os.MkdirAll(runtimeDir, 0o755); err != nil {
		t.Fatalf("mkdir runtime: %v", err)
	}
	ordersPath := filepath.Join(runtimeDir, "orders.json")
	// Stage is "merging" but has no Extra metadata.
	orders := OrdersFile{Orders: []Order{{
		ID:     "stuck-1",
		Status: OrderStatusActive,
		Stages: []Stage{{
			TaskKey: "execute",
			Skill:   "execute",
			Status:  StageStatusMerging,
		}},
	}}}
	if err := writeOrdersAtomic(ordersPath, orders); err != nil {
		t.Fatalf("write orders: %v", err)
	}

	l := New(projectDir, "noodle", config.DefaultConfig(), Dependencies{
		Runtimes:   map[string]loopruntime.Runtime{"process": newMockRuntime()},
		Worktree:   &fakeWorktree{},
		Adapter:    &fakeAdapterRunner{},
		Mise:       &fakeMise{},
		Monitor:    fakeMonitor{},
		Registry:   testLoopRegistry(),
		Now:        time.Now,
		OrdersFile: ordersPath,
	})
	l.canonical = state.State{
		Orders: map[string]state.OrderNode{
			"stuck-1": {
				OrderID:  "stuck-1",
				Status:   state.OrderActive,
				Stages:   []state.StageNode{{StageIndex: 0, Status: state.StageMerging, Skill: "execute", Runtime: "process"}},
				Metadata: map[string]string{},
			},
		},
		PendingReviews: map[string]state.PendingReviewNode{},
		Mode:           state.RunModeAuto,
		SchemaVersion:  statever.Current,
	}
	l.canonicalLoaded = true

	if err := l.reconcileMergingStages(); err != nil {
		t.Fatalf("reconcileMergingStages: %v", err)
	}

	got, err := l.currentOrders()
	if err != nil {
		t.Fatalf("currentOrders: %v", err)
	}
	var failedOrder *Order
	var scheduleRecovery *Order
	for i := range got.Orders {
		if got.Orders[i].ID == "stuck-1" {
			failedOrder = &got.Orders[i]
		}
		if isScheduleOrder(got.Orders[i]) {
			scheduleRecovery = &got.Orders[i]
		}
	}
	if failedOrder == nil {
		t.Fatalf("failed order missing after merging-stage reconciliation: %#v", got.Orders)
	}
	if failedOrder.Status != OrderStatusFailed {
		t.Errorf("order status = %q, want %q", failedOrder.Status, OrderStatusFailed)
	}
	if gotStage := failedOrder.Stages[0].Status; gotStage != StageStatusFailed {
		t.Errorf("stage status = %q, want %q", gotStage, StageStatusFailed)
	}
	if scheduleRecovery == nil || !strings.Contains(scheduleRecovery.Rationale, "stuck-1") {
		t.Fatalf("merging-stage failure did not create a durable scheduler handoff: %#v", got.Orders)
	}
}

func TestReconcileMergingStagesAdoptedSessionResetsToActive(t *testing.T) {
	projectDir := t.TempDir()
	runtimeDir := filepath.Join(projectDir, ".noodle")
	if err := os.MkdirAll(runtimeDir, 0o755); err != nil {
		t.Fatalf("mkdir runtime: %v", err)
	}
	ordersPath := filepath.Join(runtimeDir, "orders.json")
	orders := OrdersFile{Orders: []Order{testOrder("adopted-1", "execute", "execute", "claude", "claude-opus-4-6")}}
	if err := writeOrdersAtomic(ordersPath, orders); err != nil {
		t.Fatalf("write orders: %v", err)
	}

	l := New(projectDir, "noodle", config.DefaultConfig(), Dependencies{
		Runtimes:   map[string]loopruntime.Runtime{"process": newMockRuntime()},
		Worktree:   &fakeWorktree{},
		Adapter:    &fakeAdapterRunner{},
		Mise:       &fakeMise{},
		Monitor:    fakeMonitor{},
		Registry:   testLoopRegistry(),
		Now:        time.Now,
		OrdersFile: ordersPath,
	})
	l.canonical = state.State{
		Orders: map[string]state.OrderNode{
			"adopted-1": {
				OrderID: "adopted-1",
				Status:  state.OrderActive,
				Stages: []state.StageNode{{
					StageIndex: 0,
					Status:     state.StageMerging,
					Skill:      "execute",
					Runtime:    "process",
					Merge: &state.MergeRecoveryNode{
						WorktreeName: "adopted-1-0-execute",
						Mode:         "local",
					},
				}},
			},
		},
		PendingReviews: map[string]state.PendingReviewNode{},
		Mode:           state.RunModeAuto,
		SchemaVersion:  statever.Current,
	}
	l.canonicalLoaded = true

	// Simulate adopted session for this order.
	l.cooks.adoptedTargets = map[string]string{"adopted-1": "sess-adopted"}

	if err := l.reconcileMergingStages(); err != nil {
		t.Fatalf("reconcileMergingStages: %v", err)
	}

	got, err := l.currentOrders()
	if err != nil {
		t.Fatalf("currentOrders: %v", err)
	}
	if len(got.Orders) != 1 {
		t.Fatalf("expected 1 order, got %d", len(got.Orders))
	}
	if got.Orders[0].Stages[0].Status != StageStatusActive {
		t.Errorf("status = %q, want %q", got.Orders[0].Stages[0].Status, StageStatusActive)
	}
	if stage := l.canonical.Orders["adopted-1"].Stages[0]; stage.Status != state.StageRunning || stage.Merge != nil {
		t.Fatalf("canonical stage after reconcile = %#v", stage)
	}
}

func TestReconcileMergingStagesNoMergingStagesIsNoop(t *testing.T) {
	projectDir := t.TempDir()
	runtimeDir := filepath.Join(projectDir, ".noodle")
	if err := os.MkdirAll(runtimeDir, 0o755); err != nil {
		t.Fatalf("mkdir runtime: %v", err)
	}
	ordersPath := filepath.Join(runtimeDir, "orders.json")
	orders := OrdersFile{Orders: []Order{testOrder("ok-1", "execute", "execute", "claude", "claude-opus-4-6")}}
	if err := writeOrdersAtomic(ordersPath, orders); err != nil {
		t.Fatalf("write orders: %v", err)
	}

	l := New(projectDir, "noodle", config.DefaultConfig(), Dependencies{
		Runtimes:   map[string]loopruntime.Runtime{"process": newMockRuntime()},
		Worktree:   &fakeWorktree{},
		Adapter:    &fakeAdapterRunner{},
		Mise:       &fakeMise{},
		Monitor:    fakeMonitor{},
		Registry:   testLoopRegistry(),
		Now:        time.Now,
		OrdersFile: ordersPath,
	})

	if err := l.reconcileMergingStages(); err != nil {
		t.Fatalf("reconcileMergingStages: %v", err)
	}

	got, err := l.currentOrders()
	if err != nil {
		t.Fatalf("currentOrders: %v", err)
	}
	if len(got.Orders) != 1 {
		t.Fatalf("expected 1 order unchanged, got %d", len(got.Orders))
	}
	if got.Orders[0].Stages[0].Status != StageStatusPending {
		t.Errorf("status = %q, want %q", got.Orders[0].Stages[0].Status, StageStatusPending)
	}
}

func TestExtraString(t *testing.T) {
	tests := []struct {
		name  string
		extra map[string]json.RawMessage
		key   string
		want  string
	}{
		{"nil map", nil, "key", ""},
		{"missing key", map[string]json.RawMessage{"other": json.RawMessage(`"val"`)}, "key", ""},
		{"present", map[string]json.RawMessage{"key": json.RawMessage(`"hello"`)}, "key", "hello"},
		{"invalid json", map[string]json.RawMessage{"key": json.RawMessage(`not-json`)}, "key", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := extraString(tt.extra, tt.key)
			if got != tt.want {
				t.Errorf("extraString() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestUnpinnedRemoteMergeFailurePreservesIdentityThroughArchival(t *testing.T) {
	projectDir := t.TempDir()
	initGitRepoForTest(t, projectDir)
	remoteDir := filepath.Join(t.TempDir(), "remote.git")
	runGitInRepo(t, projectDir, "init", "--bare", remoteDir)
	runGitInRepo(t, projectDir, "remote", "add", "origin", remoteDir)
	runGitInRepo(t, projectDir, "push", "origin", "HEAD:refs/heads/noodle/unpinned-cook")
	remoteHead := strings.TrimSpace(gitOutputForLoopTest(t, projectDir, "rev-parse", "HEAD"))

	runtimeDir := filepath.Join(projectDir, ".noodle")
	if err := os.MkdirAll(runtimeDir, 0o755); err != nil {
		t.Fatalf("mkdir runtime: %v", err)
	}
	ordersPath := filepath.Join(runtimeDir, "orders.json")
	orders := OrdersFile{Orders: []Order{{
		ID:     "order-unpinned",
		Title:  "unpinned remote merge recovery",
		Status: OrderStatusActive,
		Stages: []Stage{{
			TaskKey: "execute",
			Skill:   "execute",
			Runtime: "process",
			Status:  StageStatusMerging,
		}},
	}}}
	if err := writeOrdersAtomic(ordersPath, orders); err != nil {
		t.Fatalf("write orders: %v", err)
	}

	l := New(projectDir, "noodle", config.DefaultConfig(), Dependencies{
		Runtimes:   map[string]loopruntime.Runtime{"process": newMockRuntime()},
		Worktree:   &fakeWorktree{},
		Adapter:    &fakeAdapterRunner{},
		Mise:       &fakeMise{},
		Monitor:    fakeMonitor{},
		Registry:   testLoopRegistry(),
		Now:        time.Now,
		OrdersFile: ordersPath,
	})
	l.canonical = state.State{
		Orders: map[string]state.OrderNode{
			"order-unpinned": {
				OrderID: "order-unpinned",
				Status:  state.OrderActive,
				Stages: []state.StageNode{{
					StageIndex: 0,
					TaskKey:    "execute",
					Skill:      "execute",
					Runtime:    "process",
					Status:     state.StageMerging,
					Merge: &state.MergeRecoveryNode{
						WorktreeName: "order-unpinned-0-execute",
						Mode:         "remote",
						Branch:       "noodle/unpinned-cook",
						RemoteHead:   "",
					},
					Attempts: []state.AttemptNode{{
						AttemptID:    "order-unpinned-0-0",
						SessionID:    "cloud-session-unpinned",
						Status:       state.AttemptCompleted,
						WorktreeName: "order-unpinned-0-execute",
					}},
				}},
			},
		},
		PendingReviews: map[string]state.PendingReviewNode{},
		Mode:           state.RunModeAuto,
		SchemaVersion:  statever.Current,
	}
	l.canonicalLoaded = true

	if err := l.reconcileMergingStages(); err != nil {
		t.Fatalf("reconcileMergingStages: %v", err)
	}

	stage := l.canonical.Orders["order-unpinned"].Stages[0]
	if stage.Status != state.StageFailed {
		t.Fatalf("stage status = %q, want %q", stage.Status, state.StageFailed)
	}
	if stage.Merge != nil {
		t.Fatalf("terminal stage retained merge node: %#v", stage.Merge)
	}
	if len(stage.Attempts) == 0 || stage.Attempts[len(stage.Attempts)-1].RemoteBranch != "noodle/unpinned-cook" {
		t.Fatalf("remote branch missing from ordinary attempt metadata: %#v", stage.Attempts)
	}
	var preservation worktreePreservation
	if err := json.Unmarshal(stage.Extra[worktreePreservationExtraKey], &preservation); err != nil {
		t.Fatalf("decode preservation metadata: %v", err)
	}
	if preservation.SessionID != "cloud-session-unpinned" {
		t.Fatalf("preservation session = %q", preservation.SessionID)
	}
	if preservation.Mode != "remote" || preservation.RemoteBranch != "noodle/unpinned-cook" {
		t.Fatalf("remote identity not preserved: %#v", preservation)
	}
	if preservation.RemoteHead != remoteHead {
		t.Fatalf("remote head = %q, want recovered exact head %q", preservation.RemoteHead, remoteHead)
	}
	if preservation.Head != remoteHead {
		t.Fatalf("head = %q, want recovered exact head %q", preservation.Head, remoteHead)
	}
	if reason := extraString(stage.Extra, failureReasonExtraKey); !strings.Contains(reason, "noodle/unpinned-cook") || !strings.Contains(reason, remoteHead) {
		t.Fatalf("failure reason missing recovery handle: %q", reason)
	}

	if err := l.reconcileFailedOrders(); err != nil {
		t.Fatalf("reconcileFailedOrders: %v", err)
	}
	updated, err := readOrders(ordersPath)
	if err != nil {
		t.Fatalf("read orders after archival: %v", err)
	}
	found := false
	for _, order := range updated.Orders {
		if order.ID == "order-unpinned" {
			found = true
		}
	}
	if !found {
		t.Fatal("startup archival deleted a failed order with unresolved merge preservation")
	}
	var scheduleRecovery *Order
	for i := range updated.Orders {
		if isScheduleOrder(updated.Orders[i]) {
			scheduleRecovery = &updated.Orders[i]
			break
		}
	}
	if scheduleRecovery == nil || !strings.Contains(scheduleRecovery.Rationale, "order-unpinned") {
		t.Fatalf("failed order retained without durable scheduler handoff: %#v", updated.Orders)
	}
	if _, ok := l.canonical.Orders["order-unpinned"]; !ok {
		t.Fatal("startup archival deleted canonical recovery state")
	}
	if len(l.reconciledFailures) != 1 || l.reconciledFailures[0].OrderID != "order-unpinned" {
		t.Fatalf("preserved failure was not handed to scheduler recovery: %#v", l.reconciledFailures)
	}
}

type warningFakeWorktree struct {
	fakeWorktree
	warnings []string
}

func (f *warningFakeWorktree) MergeWithWarnings(name string, opts ...worktree.MergeOpts) (worktree.MergeReport, error) {
	err := f.fakeWorktree.Merge(name, opts...)
	return worktree.MergeReport{Warnings: append([]string(nil), f.warnings...)}, err
}

func TestMergeCookWorktreeEmitsStructuredCleanupWarnings(t *testing.T) {
	projectDir := t.TempDir()
	runtimeDir := filepath.Join(projectDir, ".noodle")
	if err := os.MkdirAll(runtimeDir, 0o755); err != nil {
		t.Fatalf("mkdir runtime: %v", err)
	}
	wt := &warningFakeWorktree{warnings: []string{"preserved dirty worktree after merge"}}
	l := New(projectDir, "noodle", config.DefaultConfig(), Dependencies{
		Runtimes:   map[string]loopruntime.Runtime{"process": newMockRuntime()},
		Worktree:   wt,
		Adapter:    &fakeAdapterRunner{},
		Mise:       &fakeMise{},
		Monitor:    fakeMonitor{},
		Registry:   testLoopRegistry(),
		Now:        time.Now,
		OrdersFile: filepath.Join(runtimeDir, "orders.json"),
	})
	cook := &cookHandle{
		cookIdentity: cookIdentity{orderID: "order-warning", stageIndex: 0},
		worktreeName: "order-warning-0-execute",
		mergeMode:    "local",
	}
	if err := l.mergeCookWorktree(context.Background(), cook); err != nil {
		t.Fatalf("mergeCookWorktree: %v", err)
	}
	events := readNDJSON(t, filepath.Join(runtimeDir, "loop-events.ndjson"))
	merged := findEvents(events, LoopEventWorktreeMerged)
	if len(merged) != 1 {
		t.Fatalf("worktree.merged events = %d, want 1", len(merged))
	}
	var payload WorktreeMergedPayload
	if err := json.Unmarshal(merged[0].Payload, &payload); err != nil {
		t.Fatalf("decode worktree merged payload: %v", err)
	}
	if len(payload.Warnings) != 1 || !strings.Contains(payload.Warnings[0], "preserved dirty worktree") {
		t.Fatalf("durable merge event missing cleanup warning: %#v", payload)
	}
}
