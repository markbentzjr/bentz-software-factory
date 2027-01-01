package loop

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/poteto/noodle/config"
	"github.com/poteto/noodle/internal/state"
	loopruntime "github.com/poteto/noodle/runtime"
	"github.com/poteto/noodle/worktree"
)

func TestMergeFailurePreservesCookWorktreeAndMetadata(t *testing.T) {
	projectDir := t.TempDir()
	runtimeDir := filepath.Join(projectDir, ".noodle")
	if err := os.MkdirAll(runtimeDir, 0o755); err != nil {
		t.Fatalf("mkdir runtime: %v", err)
	}
	ordersPath := writeTestOrders(t, runtimeDir, OrdersFile{
		Orders: []Order{testOrder("42", "execute", "execute", "claude", "claude-opus-4-6")},
	})

	worktreeName := "42-0-execute"
	worktreePath := filepath.Join(projectDir, ".worktrees", worktreeName)
	head := strings.Repeat("a", 40)
	wt := &fakeWorktree{
		mergeErr: &worktree.MergeFailureError{
			Kind:         worktree.MergeFailureKindDirtyRoot,
			Mode:         "local",
			Branch:       "noodle/" + worktreeName,
			WorktreeName: worktreeName,
			WorktreePath: worktreePath,
			Head:         head,
			Err:          &worktree.RootDirtyError{Status: " M .noodle.toml"},
		},
	}
	runtime := newMockRuntime()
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
		t.Fatalf("merge-failure cycle: %v", err)
	}

	if len(wt.cleaned) != 0 {
		t.Fatalf("merge failure force-cleaned preserved worktree(s): %#v", wt.cleaned)
	}
	updated, err := readOrders(ordersPath)
	if err != nil {
		t.Fatalf("read orders after merge failure: %v", err)
	}
	if len(updated.Orders) == 0 || len(updated.Orders[0].Stages) == 0 {
		t.Fatalf("orders missing failed stage: %#v", updated.Orders)
	}
	stage := updated.Orders[0].Stages[0]
	if got := extraString(stage.Extra, failureKindExtraKey); got != string(worktree.MergeFailureKindDirtyRoot) {
		t.Fatalf("failure kind = %q, want %q", got, worktree.MergeFailureKindDirtyRoot)
	}
	var preservation worktreePreservation
	if err := json.Unmarshal(stage.Extra[worktreePreservationExtraKey], &preservation); err != nil {
		t.Fatalf("decode preservation metadata: %v", err)
	}
	if preservation.OrderID != "42" || preservation.StageIndex != 0 {
		t.Fatalf("preservation order/stage = %q/%d, want 42/0", preservation.OrderID, preservation.StageIndex)
	}
	if preservation.Branch != "noodle/"+worktreeName {
		t.Fatalf("preservation branch = %q", preservation.Branch)
	}
	if preservation.WorktreePath != worktreePath {
		t.Fatalf("preservation path = %q, want %q", preservation.WorktreePath, worktreePath)
	}
	if preservation.Head != head {
		t.Fatalf("preservation head = %q, want %q", preservation.Head, head)
	}
	if reason := extraString(stage.Extra, failureReasonExtraKey); !strings.Contains(reason, "dirty-root") || !strings.Contains(reason, head) {
		t.Fatalf("failure reason missing classification or recovery details: %q", reason)
	}

	var schedule *Order
	for i := range updated.Orders {
		if updated.Orders[i].ID == scheduleOrderID {
			schedule = &updated.Orders[i]
			break
		}
	}
	if schedule == nil {
		t.Fatal("merge failure did not queue scheduler recovery")
	}
	if !strings.Contains(schedule.Rationale, "reuse the preserved branch/worktree") {
		t.Fatalf("scheduler rationale does not require reusing preserved work: %q", schedule.Rationale)
	}
}

func TestCancelledCookPreservesWorktreeAndRecordsRecoveryMetadata(t *testing.T) {
	projectDir := t.TempDir()
	runtimeDir := filepath.Join(projectDir, ".noodle")
	if err := os.MkdirAll(runtimeDir, 0o755); err != nil {
		t.Fatalf("mkdir runtime: %v", err)
	}
	ordersPath := filepath.Join(runtimeDir, "orders.json")
	if err := writeOrdersAtomic(ordersPath, OrdersFile{
		Orders: []Order{{
			ID:     "order-1",
			Status: OrderStatusActive,
			Stages: []Stage{{
				TaskKey: "execute",
				Skill:   "execute",
				Status:  StageStatusActive,
			}},
		}},
	}); err != nil {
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

	cook := &cookHandle{
		cookIdentity: cookIdentity{
			orderID:    "order-1",
			stageIndex: 0,
			stage:      Stage{TaskKey: "execute", Skill: "execute"},
		},
		worktreeName: "order-1-0-execute",
		worktreePath: filepath.Join(projectDir, ".worktrees", "order-1-0-execute"),
		session: &mockSession{
			id:     "order-1-session",
			status: "cancelled",
			done:   make(chan struct{}),
		},
	}
	if err := l.handleCompletion(context.Background(), cook, StageResultCancelled, "cancelled"); err != nil {
		t.Fatalf("handleCompletion: %v", err)
	}
	if len(wt.cleaned) != 0 {
		t.Fatalf("cancellation force-cleaned cook worktree(s): %#v", wt.cleaned)
	}

	updated, err := readOrders(ordersPath)
	if err != nil {
		t.Fatalf("read orders: %v", err)
	}
	stage := updated.Orders[0].Stages[0]
	if got := extraString(stage.Extra, failureKindExtraKey); got != failureKindCancellation {
		t.Fatalf("failure kind = %q, want %q", got, failureKindCancellation)
	}
	var preservation worktreePreservation
	if err := json.Unmarshal(stage.Extra[worktreePreservationExtraKey], &preservation); err != nil {
		t.Fatalf("decode preservation metadata: %v", err)
	}
	if preservation.Branch != "order-1-0-execute" {
		t.Fatalf("preservation branch = %q", preservation.Branch)
	}
	if preservation.WorktreePath != cook.worktreePath {
		t.Fatalf("preservation path = %q, want %q", preservation.WorktreePath, cook.worktreePath)
	}
}

func TestCancellationCheckpointCapturesUncommittedWork(t *testing.T) {
	projectDir := t.TempDir()
	worktreeName := "order-1-0-execute"
	wtPath := createLinkedWorktreeForTest(t, projectDir, worktreeName)

	writeFileForLoopTest(t, filepath.Join(wtPath, "committed.txt"), "committed work\n")
	runGitInRepo(t, wtPath, "add", "committed.txt")
	runGitInRepo(t, wtPath, "commit", "-m", "partial cook commit")
	head := strings.TrimSpace(gitOutputForLoopTest(t, projectDir, "rev-parse", worktreeName))
	writeFileForLoopTest(t, filepath.Join(wtPath, "README.md"), "uncommitted tracked edit\n")
	writeFileForLoopTest(t, filepath.Join(wtPath, "notes.txt"), "untracked partial notes\n")

	app := &worktree.App{Root: projectDir, Quiet: true}
	l := New(projectDir, "noodle", config.DefaultConfig(), Dependencies{
		Runtimes: map[string]loopruntime.Runtime{"process": newMockRuntime()},
		Worktree: app,
		Adapter:  &fakeAdapterRunner{},
		Mise:     &fakeMise{},
		Monitor:  fakeMonitor{},
		Registry: testLoopRegistry(),
		Now:      time.Now,
	})
	cook := &cookHandle{
		cookIdentity: cookIdentity{
			orderID:    "order-1",
			stageIndex: 0,
			stage:      Stage{TaskKey: "execute", Skill: "execute"},
		},
		worktreeName: worktreeName,
		worktreePath: wtPath,
	}

	preservation, err := l.prepareCancellationPreservation(cook)
	if err != nil {
		t.Fatalf("prepare cancellation preservation: %v", err)
	}
	if preservation == nil {
		t.Fatal("cancellation preservation metadata missing")
	}
	if preservation.Branch != worktreeName {
		t.Fatalf("branch = %q, want %q", preservation.Branch, worktreeName)
	}
	if preservation.WorktreePath != wtPath {
		t.Fatalf("path = %q, want %q", preservation.WorktreePath, wtPath)
	}
	if preservation.Head != head {
		t.Fatalf("head = %q, want %q", preservation.Head, head)
	}
	if !preservation.Dirty {
		t.Fatal("preservation did not detect uncommitted work")
	}
	if preservation.CheckpointPath == "" {
		t.Fatal("checkpoint path missing for dirty cancelled worktree")
	}
	patch, err := os.ReadFile(filepath.Join(preservation.CheckpointPath, "checkpoint.patch"))
	if err != nil {
		t.Fatalf("read checkpoint patch: %v", err)
	}
	if !strings.Contains(string(patch), "uncommitted tracked edit") {
		t.Fatalf("checkpoint patch missing tracked edit: %q", string(patch))
	}
	notes, err := os.ReadFile(filepath.Join(preservation.CheckpointPath, "untracked", "notes.txt"))
	if err != nil {
		t.Fatalf("read checkpoint untracked file: %v", err)
	}
	if string(notes) != "untracked partial notes\n" {
		t.Fatalf("checkpoint notes = %q", string(notes))
	}
	if _, err := os.Stat(wtPath); err != nil {
		t.Fatalf("cancelled worktree missing after preservation: %v", err)
	}
}

func TestRestartStaleRunningStagePreservesInterruptedCookWork(t *testing.T) {
	projectDir := t.TempDir()
	worktreeName := "order-1-0-execute"
	wtPath := createLinkedWorktreeForTest(t, projectDir, worktreeName)
	writeFileForLoopTest(t, filepath.Join(wtPath, "committed.txt"), "committed work\n")
	runGitInRepo(t, wtPath, "add", "committed.txt")
	runGitInRepo(t, wtPath, "commit", "-m", "partial cook commit")
	head := strings.TrimSpace(gitOutputForLoopTest(t, projectDir, "rev-parse", worktreeName))
	remoteDir := filepath.Join(t.TempDir(), "remote.git")
	runGitInRepo(t, projectDir, "init", "--bare", remoteDir)
	runGitInRepo(t, projectDir, "remote", "add", "origin", remoteDir)
	runGitInRepo(t, projectDir, "push", "origin", "HEAD:refs/heads/noodle/remote-cook")
	runGitInRepo(t, projectDir, "fetch", "origin")
	remoteHead := strings.TrimSpace(gitOutputForLoopTest(t, projectDir, "rev-parse", "refs/remotes/origin/noodle/remote-cook"))
	writeFileForLoopTest(t, filepath.Join(wtPath, "README.md"), "interrupted uncommitted edit\n")

	runtimeDir := filepath.Join(projectDir, ".noodle")
	sessionID := "interrupted-session"
	sessionDir := filepath.Join(runtimeDir, "sessions", sessionID)
	if err := os.MkdirAll(sessionDir, 0o755); err != nil {
		t.Fatalf("mkdir runtime: %v", err)
	}
	if err := os.WriteFile(filepath.Join(sessionDir, "spawn.json"), []byte(`{"sync":{"type":"branch","branch":"noodle/remote-cook"}}`), 0o644); err != nil {
		t.Fatalf("write spawn metadata: %v", err)
	}
	ordersPath := filepath.Join(runtimeDir, "orders.json")
	if err := writeOrdersAtomic(ordersPath, OrdersFile{Orders: []Order{{
		ID:     "order-1",
		Status: OrderStatusActive,
		Stages: []Stage{{TaskKey: "execute", Skill: "execute", Status: StageStatusActive}},
	}}}); err != nil {
		t.Fatalf("write orders: %v", err)
	}

	l := New(projectDir, "noodle", config.DefaultConfig(), Dependencies{
		Runtimes:   map[string]loopruntime.Runtime{"process": newMockRuntime()},
		Worktree:   &worktree.App{Root: projectDir, Quiet: true},
		Adapter:    &fakeAdapterRunner{},
		Mise:       &fakeMise{},
		Monitor:    fakeMonitor{},
		Registry:   testLoopRegistry(),
		Now:        time.Now,
		OrdersFile: ordersPath,
	})
	l.canonical = state.State{
		Orders: map[string]state.OrderNode{
			"order-1": {
				OrderID: "order-1",
				Status:  state.OrderActive,
				Stages: []state.StageNode{{
					StageIndex: 0,
					TaskKey:    "execute",
					Skill:      "execute",
					Status:     state.StageRunning,
					Attempts: []state.AttemptNode{{
						AttemptID:    "order-1-0-0",
						SessionID:    sessionID,
						Status:       state.AttemptRunning,
						WorktreeName: worktreeName,
					}},
				}},
			},
		},
		Mode: state.RunModeAuto,
	}

	if err := l.reconcileStaleDispatchStages(); err != nil {
		t.Fatalf("reconcile stale dispatch stages: %v", err)
	}

	stage := l.canonical.Orders["order-1"].Stages[0]
	if stage.Status != state.StagePending {
		t.Fatalf("canonical stage status = %q, want %q", stage.Status, state.StagePending)
	}
	if got := extraString(stage.Extra, failureKindExtraKey); got != failureKindCancellation {
		t.Fatalf("failure kind = %q, want %q", got, failureKindCancellation)
	}
	var preservation worktreePreservation
	if err := json.Unmarshal(stage.Extra[worktreePreservationExtraKey], &preservation); err != nil {
		t.Fatalf("decode restart preservation metadata: %v", err)
	}
	if preservation.Branch != worktreeName || preservation.RemoteBranch != "noodle/remote-cook" ||
		preservation.RemoteHead != remoteHead || preservation.WorktreePath != wtPath || preservation.Head != head {
		t.Fatalf("incomplete restart preservation metadata: %#v", preservation)
	}
	if preservation.CheckpointPath == "" {
		t.Fatal("restart preservation missing checkpoint for dirty interrupted worktree")
	}
	patch, err := os.ReadFile(filepath.Join(preservation.CheckpointPath, "checkpoint.patch"))
	if err != nil {
		t.Fatalf("read restart checkpoint patch: %v", err)
	}
	if !strings.Contains(string(patch), "interrupted uncommitted edit") {
		t.Fatalf("restart checkpoint patch missing interrupted edit: %q", string(patch))
	}

	updated, err := readOrders(ordersPath)
	if err != nil {
		t.Fatalf("read orders after stale-dispatch reconcile: %v", err)
	}
	legacyStage := updated.Orders[0].Stages[0]
	if legacyStage.Status != StageStatusPending {
		t.Fatalf("legacy stage status = %q, want %q", legacyStage.Status, StageStatusPending)
	}
	if !hasWorktreePreservationMetadata(legacyStage.Extra) {
		t.Fatalf("legacy stage missing preservation metadata after restart reconcile: %#v", legacyStage.Extra)
	}
}

func TestWorktreePreservationSummaryIncludesRemoteRecoveryRefs(t *testing.T) {
	summary := worktreePreservationSummary(&worktreePreservation{
		OrderID:      "order-1",
		StageIndex:   0,
		Branch:       "order-1-0-execute",
		RemoteBranch: "noodle/remote-cook",
		RemoteHead:   strings.Repeat("b", 40),
		WorktreePath: `C:\recovery\worktree`,
	})
	for _, want := range []string{"branch order-1-0-execute", "remote branch noodle/remote-cook", "remote head " + strings.Repeat("b", 40)} {
		if !strings.Contains(summary, want) {
			t.Fatalf("preservation summary missing %q: %q", want, summary)
		}
	}
}

func TestPreservedWorktreeRetrySkipsResetAndPromptsReuse(t *testing.T) {
	projectDir := t.TempDir()
	worktreeName := "order-1-0-execute"
	wtPath := createLinkedWorktreeForTest(t, projectDir, worktreeName)
	writeFileForLoopTest(t, filepath.Join(wtPath, "README.md"), "preserved uncommitted edit\n")
	writeFileForLoopTest(t, filepath.Join(wtPath, "partial.txt"), "preserved untracked work\n")
	if err := os.MkdirAll(filepath.Join(projectDir, ".noodle"), 0o755); err != nil {
		t.Fatalf("mkdir runtime: %v", err)
	}

	preservation := worktreePreservation{
		OrderID:      "order-1",
		StageIndex:   0,
		WorktreeName: worktreeName,
		WorktreePath: wtPath,
		Branch:       worktreeName,
		Mode:         "local",
		FailureKind:  failureKindCancellation,
		Dirty:        true,
	}
	raw, err := json.Marshal(preservation)
	if err != nil {
		t.Fatalf("marshal preservation: %v", err)
	}
	stage := Stage{
		TaskKey: "execute",
		Skill:   "execute",
		Extra:   map[string]json.RawMessage{worktreePreservationExtraKey: raw},
	}
	order := Order{ID: "order-1", Status: OrderStatusActive, Stages: []Stage{stage}}
	cand := dispatchCandidate{OrderID: order.ID, StageIndex: 0, Stage: stage}

	rt := newMockRuntime()
	l := New(projectDir, "noodle", config.DefaultConfig(), Dependencies{
		Runtimes:   map[string]loopruntime.Runtime{"process": rt},
		Worktree:   &fakeWorktree{},
		Adapter:    &fakeAdapterRunner{},
		Mise:       &fakeMise{},
		Monitor:    fakeMonitor{},
		Registry:   testLoopRegistry(),
		Now:        time.Now,
		OrdersFile: filepath.Join(projectDir, ".noodle", "orders.json"),
	})
	if err := l.spawnCook(context.Background(), cand, order, spawnOptions{attempt: 1}); err != nil {
		t.Fatalf("spawnCook: %v", err)
	}

	readme, err := os.ReadFile(filepath.Join(wtPath, "README.md"))
	if err != nil {
		t.Fatalf("read preserved README: %v", err)
	}
	if string(readme) != "preserved uncommitted edit\n" {
		t.Fatalf("preserved tracked edit was reset: %q", string(readme))
	}
	if _, err := os.Stat(filepath.Join(wtPath, "partial.txt")); err != nil {
		t.Fatalf("preserved untracked file missing after retry spawn: %v", err)
	}
	rt.mu.Lock()
	defer rt.mu.Unlock()
	if len(rt.calls) != 1 {
		t.Fatalf("dispatch calls = %d, want 1", len(rt.calls))
	}
	prompt := rt.calls[0].Prompt
	if !strings.Contains(prompt, "Preserved recovery state") || !strings.Contains(prompt, worktreeName) {
		t.Fatalf("retry prompt missing preserved-worktree reuse context: %q", prompt)
	}
}

func TestRetryWithoutPreservationMetadataParksDirtyWorktree(t *testing.T) {
	projectDir := t.TempDir()
	worktreeName := "order-1-0-execute"
	wtPath := createLinkedWorktreeForTest(t, projectDir, worktreeName)
	writeFileForLoopTest(t, filepath.Join(wtPath, "README.md"), "dirty tracked edit\n")
	writeFileForLoopTest(t, filepath.Join(wtPath, "partial.txt"), "dirty untracked edit\n")
	runtimeDir := filepath.Join(projectDir, ".noodle")
	if err := os.MkdirAll(runtimeDir, 0o755); err != nil {
		t.Fatalf("mkdir runtime: %v", err)
	}
	ordersPath := writeTestOrders(t, runtimeDir, OrdersFile{
		Orders: []Order{testOrder("order-1", "execute", "execute", "claude", "claude-opus-4-6")},
	})

	rt := newMockRuntime()
	l := New(projectDir, "noodle", config.DefaultConfig(), Dependencies{
		Runtimes:   map[string]loopruntime.Runtime{"process": rt},
		Worktree:   &worktree.App{Root: projectDir, Quiet: true},
		Adapter:    &fakeAdapterRunner{},
		Mise:       &fakeMise{},
		Monitor:    fakeMonitor{},
		Registry:   testLoopRegistry(),
		Now:        time.Now,
		OrdersFile: ordersPath,
	})
	stage := testOrder("order-1", "execute", "execute", "claude", "claude-opus-4-6").Stages[0]
	cand := dispatchCandidate{OrderID: "order-1", StageIndex: 0, Stage: stage}
	if err := l.spawnCook(context.Background(), cand, Order{ID: "order-1", Stages: []Stage{stage}}, spawnOptions{attempt: 1}); err != nil {
		t.Fatalf("spawnCook: %v", err)
	}

	readme, err := os.ReadFile(filepath.Join(wtPath, "README.md"))
	if err != nil {
		t.Fatalf("read dirty README: %v", err)
	}
	if string(readme) != "dirty tracked edit\n" {
		t.Fatalf("dirty tracked worktree was reset: %q", readme)
	}
	partial, err := os.ReadFile(filepath.Join(wtPath, "partial.txt"))
	if err != nil {
		t.Fatalf("read dirty untracked file: %v", err)
	}
	if string(partial) != "dirty untracked edit\n" {
		t.Fatalf("dirty untracked worktree file changed: %q", partial)
	}
	rt.mu.Lock()
	defer rt.mu.Unlock()
	if len(rt.calls) != 0 {
		t.Fatalf("dispatched retry against dirty worktree with no recovery record: %d call(s)", len(rt.calls))
	}
}

func TestWorktreePreservationMetadataWriteFailureReturnsError(t *testing.T) {
	projectDir := t.TempDir()
	runtimeDir := filepath.Join(projectDir, ".noodle")
	if err := os.MkdirAll(filepath.Join(runtimeDir, "state.snapshot.json"), 0o755); err != nil {
		t.Fatalf("block canonical snapshot path: %v", err)
	}
	l := New(projectDir, "noodle", config.DefaultConfig(), Dependencies{
		Runtimes: map[string]loopruntime.Runtime{"process": newMockRuntime()},
		Worktree: &fakeWorktree{},
		Adapter:  &fakeAdapterRunner{},
		Mise:     &fakeMise{},
		Monitor:  fakeMonitor{},
		Registry: testLoopRegistry(),
		Now:      time.Now,
	})
	l.canonicalLoaded = true
	l.canonical.Orders = map[string]state.OrderNode{
		"order-1": {
			OrderID: "order-1",
			Stages:  []state.StageNode{{StageIndex: 0, TaskKey: "execute"}},
		},
	}
	cook := &cookHandle{
		cookIdentity: cookIdentity{orderID: "order-1", stageIndex: 0},
		preservation: &worktreePreservation{
			OrderID:    "order-1",
			StageIndex: 0,
			Branch:     "order-1-0-execute",
			Dirty:      true,
		},
	}
	if err := l.persistWorktreePreservationMetadata(cook); err == nil {
		t.Fatal("preservation metadata write failure was ignored")
	}
}

func TestUnpinnedRemoteCompletionFailsBeforeMergingAndPreservesBranch(t *testing.T) {
	projectDir := t.TempDir()
	runtimeDir := filepath.Join(projectDir, ".noodle")
	if err := os.MkdirAll(runtimeDir, 0o755); err != nil {
		t.Fatalf("mkdir runtime: %v", err)
	}
	ordersPath := writeTestOrders(t, runtimeDir, OrdersFile{
		Orders: []Order{testOrder("42", "execute", "execute", "claude", "claude-opus-4-6")},
	})

	runtime := newMockRuntime()
	wt := &fakeWorktree{}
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
	sessionID := runtime.sessions[0].ID()
	branch := "noodle/" + sessionID
	sessionDir := filepath.Join(runtimeDir, "sessions", sessionID)
	if err := os.MkdirAll(sessionDir, 0o755); err != nil {
		t.Fatalf("mkdir session metadata: %v", err)
	}
	if err := os.WriteFile(filepath.Join(sessionDir, "spawn.json"), []byte(`{"sync":{"type":"branch","branch":"`+branch+`"}}`), 0o644); err != nil {
		t.Fatalf("write terminal sync metadata: %v", err)
	}
	runtime.sessions[0].complete("completed")
	if err := l.Cycle(context.Background()); err != nil {
		t.Fatalf("unpinned remote completion cycle: %v", err)
	}

	if len(wt.remoteMerged) != 0 || len(wt.merged) != 0 {
		t.Fatalf("unpinned remote completion attempted a merge: remote=%#v local=%#v", wt.remoteMerged, wt.merged)
	}
	updated, err := readOrders(ordersPath)
	if err != nil {
		t.Fatalf("read orders after unpinned completion: %v", err)
	}
	if len(updated.Orders) == 0 || len(updated.Orders[0].Stages) == 0 {
		t.Fatalf("orders missing failed stage: %#v", updated.Orders)
	}
	stage := updated.Orders[0].Stages[0]
	if stage.Status != StageStatusFailed {
		t.Fatalf("stage status = %q, want %q", stage.Status, StageStatusFailed)
	}
	canonicalStage := l.canonical.Orders["42"].Stages[0]
	if canonicalStage.Status != state.StageFailed {
		t.Fatalf("canonical stage status = %q, want %q", canonicalStage.Status, state.StageFailed)
	}
	if canonicalStage.Merge != nil {
		t.Fatalf("unpinned remote completion entered merging state: %#v", canonicalStage.Merge)
	}
	if len(canonicalStage.Attempts) == 0 || canonicalStage.Attempts[len(canonicalStage.Attempts)-1].RemoteBranch != branch {
		t.Fatalf("remote branch missing from ordinary attempt metadata: %#v", canonicalStage.Attempts)
	}
	var preservation worktreePreservation
	if err := json.Unmarshal(stage.Extra[worktreePreservationExtraKey], &preservation); err != nil {
		t.Fatalf("decode preservation metadata: %v", err)
	}
	if preservation.SessionID != sessionID {
		t.Fatalf("preservation session = %q, want %q", preservation.SessionID, sessionID)
	}
	if preservation.Mode != "remote" || preservation.RemoteBranch != branch {
		t.Fatalf("remote delivery identity not preserved: %#v", preservation)
	}
	if reason := extraString(stage.Extra, failureReasonExtraKey); !strings.Contains(reason, branch) || !strings.Contains(reason, sessionID) {
		t.Fatalf("failure reason missing remote recovery handle: %q", reason)
	}
}

func TestRemoteMergeFailurePreservesExpectedHead(t *testing.T) {
	expectedHead := strings.Repeat("a", 40)
	replacementHead := strings.Repeat("b", 40)
	l := &Loop{projectDir: t.TempDir()}
	cook := &cookHandle{
		cookIdentity: cookIdentity{orderID: "order-1", stageIndex: 0},
		worktreeName: "order-1-0-execute",
		mergeMode:    "remote",
		mergeBranch:  "noodle/remote-cook",
		mergeHead:    expectedHead,
	}
	preservation := l.buildWorktreePreservation(cook, string(worktree.MergeFailureKindCommand), &worktree.MergeFailureError{
		Kind:   worktree.MergeFailureKindCommand,
		Mode:   "remote",
		Branch: "noodle/remote-cook",
		Head:   replacementHead,
	})
	if preservation == nil {
		t.Fatal("remote merge preservation metadata missing")
	}
	if preservation.RemoteHead != expectedHead {
		t.Fatalf("remote preservation head = %q, want expected cook head %q", preservation.RemoteHead, expectedHead)
	}
	if preservation.Head != expectedHead {
		t.Fatalf("preservation head = %q, want expected cook head %q", preservation.Head, expectedHead)
	}
}

func TestControlStopKillMetadataFailureRetainsRecoveryHandle(t *testing.T) {
	projectDir := t.TempDir()
	runtimeDir := filepath.Join(projectDir, ".noodle")
	if err := os.MkdirAll(filepath.Join(runtimeDir, "state.snapshot.json"), 0o755); err != nil {
		t.Fatalf("block canonical snapshot path: %v", err)
	}
	l := New(projectDir, "noodle", config.DefaultConfig(), Dependencies{
		Runtimes: map[string]loopruntime.Runtime{"process": newMockRuntime()},
		Worktree: &fakeWorktree{},
		Adapter:  &fakeAdapterRunner{},
		Mise:     &fakeMise{},
		Monitor:  fakeMonitor{},
		Registry: testLoopRegistry(),
		Now:      time.Now,
	})
	l.canonicalLoaded = true
	l.canonical.Orders = map[string]state.OrderNode{
		"order-1": {
			OrderID: "order-1",
			Status:  state.OrderActive,
			Stages:  []state.StageNode{{StageIndex: 0, TaskKey: "execute", Status: state.StageRunning}},
		},
	}
	session := &mockSession{id: "session-cancel", status: "running", done: make(chan struct{})}
	cook := &cookHandle{
		cookIdentity: cookIdentity{
			orderID:    "order-1",
			stageIndex: 0,
			stage:      Stage{TaskKey: "execute", Skill: "execute"},
		},
		worktreeName: "order-1-0-execute",
		worktreePath: filepath.Join(projectDir, ".worktrees", "order-1-0-execute"),
		session:      session,
	}
	l.cooks.activeCooksByOrder["order-1"] = cook

	if err := l.controlStopKill(cook); err == nil {
		t.Fatal("cancellation metadata write failure was ignored")
	}
	if session.status != "running" {
		t.Fatalf("session was killed before durable cancellation metadata: status %q", session.status)
	}
	if _, ok := l.cooks.activeCooksByOrder["order-1"]; !ok {
		t.Fatal("cancellation metadata failure dropped the only in-memory recovery handle")
	}
}

func TestCancelledCompletionMetadataFailureRetainsRecoveryHandle(t *testing.T) {
	projectDir := t.TempDir()
	runtimeDir := filepath.Join(projectDir, ".noodle")
	if err := os.MkdirAll(filepath.Join(runtimeDir, "state.snapshot.json"), 0o755); err != nil {
		t.Fatalf("block canonical snapshot path: %v", err)
	}
	l := New(projectDir, "noodle", config.DefaultConfig(), Dependencies{
		Runtimes: map[string]loopruntime.Runtime{"process": newMockRuntime()},
		Worktree: &fakeWorktree{},
		Adapter:  &fakeAdapterRunner{},
		Mise:     &fakeMise{},
		Monitor:  fakeMonitor{},
		Registry: testLoopRegistry(),
		Now:      time.Now,
	})
	l.canonicalLoaded = true
	l.canonical.Orders = map[string]state.OrderNode{
		"order-1": {
			OrderID: "order-1",
			Status:  state.OrderActive,
			Stages:  []state.StageNode{{StageIndex: 0, TaskKey: "execute", Status: state.StageRunning}},
		},
	}
	session := &mockSession{id: "session-cancelled", status: "cancelled", done: make(chan struct{})}
	cook := &cookHandle{
		cookIdentity: cookIdentity{
			orderID:    "order-1",
			stageIndex: 0,
			stage:      Stage{TaskKey: "execute", Skill: "execute"},
		},
		worktreeName: "order-1-0-execute",
		worktreePath: filepath.Join(projectDir, ".worktrees", "order-1-0-execute"),
		session:      session,
	}
	l.cooks.activeCooksByOrder["order-1"] = cook

	err := l.applyStageResult(context.Background(), StageResult{
		OrderID:     "order-1",
		StageIndex:  0,
		Status:      StageResultCancelled,
		SessionID:   session.ID(),
		CompletedAt: time.Now(),
	})
	if err == nil {
		t.Fatal("cancellation metadata write failure was ignored")
	}
	if _, ok := l.cooks.activeCooksByOrder["order-1"]; !ok {
		t.Fatal("cancelled completion metadata failure dropped the only in-memory recovery handle")
	}
}

func writeFileForLoopTest(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func gitOutputForLoopTest(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("git %s failed: %v", strings.Join(args, " "), err)
	}
	return string(out)
}

func TestControlStopKillPreservesDispatchKnownRemoteBranchBeforeTerminalSync(t *testing.T) {
	projectDir := t.TempDir()
	initGitRepoForTest(t, projectDir)
	remoteDir := filepath.Join(t.TempDir(), "remote.git")
	runGitInRepo(t, projectDir, "init", "--bare", remoteDir)
	runGitInRepo(t, projectDir, "remote", "add", "origin", remoteDir)
	runGitInRepo(t, projectDir, "push", "origin", "HEAD:refs/heads/noodle/cloud-session")
	remoteHead := strings.TrimSpace(gitOutputForLoopTest(t, projectDir, "rev-parse", "HEAD"))

	runtimeDir := filepath.Join(projectDir, ".noodle")
	sessionID := "cloud-session"
	sessionDir := filepath.Join(runtimeDir, "sessions", sessionID)
	if err := os.MkdirAll(sessionDir, 0o755); err != nil {
		t.Fatalf("mkdir session dir: %v", err)
	}
	// This is the production pre-terminal cancellation instant: dispatch
	// metadata already knows the delivery branch, while spawn.json has no
	// terminal sync result yet.
	if err := os.WriteFile(filepath.Join(sessionDir, "spawn.json"), []byte(`{"session_id":"cloud-session","runtime":"devin","delivery":{"type":"branch","branch":"noodle/cloud-session"}}`), 0o644); err != nil {
		t.Fatalf("write spawn metadata: %v", err)
	}
	ordersPath := filepath.Join(runtimeDir, "orders.json")
	if err := writeOrdersAtomic(ordersPath, OrdersFile{Orders: []Order{{
		ID:     "order-remote-cancel",
		Status: OrderStatusActive,
		Stages: []Stage{{TaskKey: "execute", Skill: "execute", Runtime: "devin", Status: StageStatusActive}},
	}}}); err != nil {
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
	session := &mockSession{id: sessionID, status: "running", done: make(chan struct{})}
	cook := &cookHandle{
		cookIdentity: cookIdentity{
			orderID:    "order-remote-cancel",
			stageIndex: 0,
			stage:      Stage{TaskKey: "execute", Skill: "execute", Runtime: "devin"},
		},
		worktreeName: "order-remote-cancel-0-execute",
		worktreePath: filepath.Join(projectDir, ".worktrees", "order-remote-cancel-0-execute"),
		session:      session,
	}
	l.cooks.activeCooksByOrder[cook.orderID] = cook

	if err := l.controlStopKill(cook); err != nil {
		t.Fatalf("controlStopKill: %v", err)
	}
	if session.status != "killed" {
		t.Fatalf("session status = %q, want killed", session.status)
	}

	updated, err := readOrders(ordersPath)
	if err != nil {
		t.Fatalf("read orders: %v", err)
	}
	var preservation worktreePreservation
	if err := json.Unmarshal(updated.Orders[0].Stages[0].Extra[worktreePreservationExtraKey], &preservation); err != nil {
		t.Fatalf("decode preservation metadata: %v", err)
	}
	if preservation.SessionID != sessionID {
		t.Fatalf("session identity = %q, want %q", preservation.SessionID, sessionID)
	}
	if preservation.Mode != "remote" || preservation.RemoteBranch != "noodle/cloud-session" {
		t.Fatalf("dispatch-known remote identity lost: %#v", preservation)
	}
	if preservation.RemoteHead != remoteHead {
		t.Fatalf("remote head = %q, want %q", preservation.RemoteHead, remoteHead)
	}
}

func TestControlStopAllWritesCancellationPreservation(t *testing.T) {
	projectDir := t.TempDir()
	runtimeDir := filepath.Join(projectDir, ".noodle")
	if err := os.MkdirAll(runtimeDir, 0o755); err != nil {
		t.Fatalf("mkdir runtime: %v", err)
	}
	ordersPath := filepath.Join(runtimeDir, "orders.json")
	if err := writeOrdersAtomic(ordersPath, OrdersFile{Orders: []Order{{
		ID:     "order-stop-all",
		Status: OrderStatusActive,
		Stages: []Stage{{TaskKey: "execute", Skill: "execute", Status: StageStatusActive}},
	}}}); err != nil {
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
	session := &mockSession{id: "stop-all-session", status: "running", done: make(chan struct{})}
	cook := &cookHandle{
		cookIdentity: cookIdentity{
			orderID:    "order-stop-all",
			stageIndex: 0,
			stage:      Stage{TaskKey: "execute", Skill: "execute"},
		},
		worktreeName: "order-stop-all-0-execute",
		worktreePath: filepath.Join(projectDir, ".worktrees", "order-stop-all-0-execute"),
		session:      session,
	}
	l.cooks.activeCooksByOrder[cook.orderID] = cook
	l.startSessionWatcher(context.Background(), cook, false)

	l.controlStopAll()
	l.watcherWG.Wait()
	if err := l.drainCompletions(context.Background()); err != nil {
		t.Fatalf("drainCompletions: %v", err)
	}

	if session.status != "killed" {
		t.Fatalf("session status = %q, want killed", session.status)
	}
	updated, err := readOrders(ordersPath)
	if err != nil {
		t.Fatalf("read orders: %v", err)
	}
	extra := updated.Orders[0].Stages[0].Extra
	if !hasWorktreePreservationMetadata(extra) {
		t.Fatalf("stop-all did not write cancellation preservation metadata: %#v", extra)
	}
	var preservation worktreePreservation
	if err := json.Unmarshal(extra[worktreePreservationExtraKey], &preservation); err != nil {
		t.Fatalf("decode preservation: %v", err)
	}
	if preservation.SessionID != session.ID() || preservation.Branch == "" || preservation.FailureKind != failureKindCancellation {
		t.Fatalf("incomplete stop-all preservation: %#v", preservation)
	}
	if _, active := l.cooks.activeCooksByOrder[cook.orderID]; active {
		t.Fatal("stop-all left force-killed cook active after watcher completion")
	}
}
