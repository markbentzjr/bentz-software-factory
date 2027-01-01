package loop

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/poteto/noodle/config"
	loopruntime "github.com/poteto/noodle/runtime"
	"github.com/poteto/noodle/worktree"
)

func createLinkedWorktreeAtPathForTest(t *testing.T, projectDir, name, worktreePath string) string {
	t.Helper()
	initGitRepoForTest(t, projectDir)
	runGitInRepo(t, projectDir, "worktree", "add", worktreePath, "-b", name)
	return worktreePath
}

type shutdownTerminateProbeSession struct {
	*mockSession
	onTerminate func()
}

func (s *shutdownTerminateProbeSession) Terminate() error {
	if s.onTerminate != nil {
		s.onTerminate()
	}
	return s.mockSession.Terminate()
}

func TestControlKillWatcherCancellationCompletesStage(t *testing.T) {
	l, ordersPath := newCancellationInvariantTestLoop(t, "order-control-kill-watcher", 1)
	orderID := "order-control-kill-watcher"
	session := &mockSession{id: "control-kill-watcher-session", status: "running", done: make(chan struct{})}
	cook := newCancellationInvariantCook(l, orderID, "order-control-kill-watcher-0-execute", session)
	l.startSessionWatcher(context.Background(), cook, false)

	if err := l.controlKill(cook.worktreeName); err != nil {
		t.Fatalf("controlKill: %v", err)
	}
	l.watcherWG.Wait()
	if err := l.drainCompletions(context.Background()); err != nil {
		t.Fatalf("drainCompletions: %v", err)
	}

	if _, active := l.cooks.activeCooksByOrder[orderID]; active {
		t.Fatal("cancelled cook remains active after watcher completion")
	}
	orders, err := readOrders(ordersPath)
	if err != nil {
		t.Fatalf("read orders: %v", err)
	}
	if got := orders.Orders[0].Stages[0].Status; got == StageStatusActive || got == StageStatusPending {
		t.Fatalf("cancelled stage status = %q, want terminal failure transition", got)
	}
}

func TestCancellationFinalizationMetadataCorruptionStillCapturesDirtyCheckpoint(t *testing.T) {
	projectDir := t.TempDir()
	worktreeName := "order-corrupt-final-0-execute"
	wtPath := createLinkedWorktreeAtPathForTest(t, projectDir, worktreeName, filepath.Join(projectDir, "recovered-checkouts", worktreeName))
	runtimeDir := filepath.Join(projectDir, ".noodle")
	sessionID := "corrupt-final-cloud-session"
	sessionDir := filepath.Join(runtimeDir, "sessions", sessionID)
	if err := os.MkdirAll(sessionDir, 0o755); err != nil {
		t.Fatalf("mkdir session dir: %v", err)
	}
	validMetadata := `{"session_id":"corrupt-final-cloud-session","runtime":"devin","worktree_path":"` + filepath.ToSlash(wtPath) + `","delivery":{"type":"branch","branch":"noodle/corrupt-final-cloud-session"}}`
	if err := os.WriteFile(filepath.Join(sessionDir, "spawn.json"), []byte(validMetadata), 0o644); err != nil {
		t.Fatalf("write spawn metadata: %v", err)
	}
	ordersPath := filepath.Join(runtimeDir, "orders.json")
	if err := writeOrdersAtomic(ordersPath, OrdersFile{Orders: []Order{{
		ID:     "order-corrupt-final",
		Status: OrderStatusActive,
		Stages: []Stage{{TaskKey: "execute", Skill: "execute", Runtime: "devin", Status: StageStatusActive}},
	}}}); err != nil {
		t.Fatalf("write orders: %v", err)
	}

	app := &worktree.App{Root: projectDir, Quiet: true}
	l := New(projectDir, "noodle", config.DefaultConfig(), Dependencies{
		Runtimes:   map[string]loopruntime.Runtime{"process": newMockRuntime()},
		Worktree:   app,
		Adapter:    &fakeAdapterRunner{},
		Mise:       &fakeMise{},
		Monitor:    fakeMonitor{},
		Registry:   testLoopRegistry(),
		Now:        time.Now,
		OrdersFile: ordersPath,
	})
	base := &mockSession{id: sessionID, status: "running", done: make(chan struct{})}
	session := &hookedForceKillSession{
		mockSession: base,
		onForceKill: func() {
			if err := os.WriteFile(filepath.Join(wtPath, "README.md"), []byte("final pre-kill edit\n"), 0o644); err != nil {
				t.Errorf("write final pre-kill edit: %v", err)
			}
			if err := os.WriteFile(filepath.Join(sessionDir, "spawn.json"), []byte(`{"runtime":"devin","delivery":`), 0o644); err != nil {
				t.Errorf("corrupt spawn metadata: %v", err)
			}
		},
	}
	cook := &cookHandle{
		cookIdentity: cookIdentity{
			orderID:    "order-corrupt-final",
			stageIndex: 0,
			stage:      Stage{TaskKey: "execute", Skill: "execute", Runtime: "devin"},
		},
		worktreeName:      worktreeName,
		worktreePath:      wtPath,
		session:           session,
		dispatchedRuntime: "devin",
	}
	l.cooks.activeCooksByOrder[cook.orderID] = cook

	if err := l.controlStopKill(cook); err != nil {
		t.Fatalf("controlStopKill: %v", err)
	}
	preservation := readCancellationPreservationForTest(t, ordersPath, cook.orderID, 0)
	if !preservation.Dirty {
		t.Fatalf("final dirty worktree state missing after metadata degradation: %#v", preservation)
	}
	if preservation.CheckpointPath == "" {
		t.Fatalf("final dirty checkpoint missing after metadata degradation: %#v", preservation)
	}
	if !strings.Contains(preservation.MetadataError, "spawn metadata") {
		t.Fatalf("metadata degradation missing from final preservation: %#v", preservation)
	}
	if preservation.RemoteBranch != "noodle/"+sessionID {
		t.Fatalf("remote identity not monotonically preserved: %#v", preservation)
	}
}

func TestRecoverAdoptedSessionsBuildsFirstClassRecoveryHandle(t *testing.T) {
	projectDir := t.TempDir()
	runtimeDir := filepath.Join(projectDir, ".noodle")
	sessionID := "adopted-cloud-handle"
	sessionDir := filepath.Join(runtimeDir, "sessions", sessionID)
	if err := os.MkdirAll(sessionDir, 0o755); err != nil {
		t.Fatalf("mkdir session dir: %v", err)
	}
	worktreePath := filepath.Join(projectDir, ".worktrees", "order-adopted-handle-0-execute")
	metadata := `{"session_id":"adopted-cloud-handle","runtime":"devin","worktree_path":"` + filepath.ToSlash(worktreePath) + `","delivery":{"type":"branch","branch":"noodle/adopted-cloud-handle"}}`
	if err := os.WriteFile(filepath.Join(sessionDir, "spawn.json"), []byte(metadata), 0o644); err != nil {
		t.Fatalf("write spawn metadata: %v", err)
	}
	ordersPath := filepath.Join(runtimeDir, "orders.json")
	if err := writeOrdersAtomic(ordersPath, OrdersFile{Orders: []Order{{
		ID:     "order-adopted-handle",
		Status: OrderStatusActive,
		Stages: []Stage{{TaskKey: "execute", Skill: "execute", Runtime: "devin", Status: StageStatusActive}},
	}}}); err != nil {
		t.Fatalf("write orders: %v", err)
	}
	session := &mockSession{id: sessionID, status: "running", done: make(chan struct{})}
	rt := newMockRuntime()
	rt.recovered = []loopruntime.RecoveredSession{{
		OrderID:       "order-adopted-handle",
		SessionHandle: session,
		RuntimeName:   "devin",
		Reason:        "test recovery",
	}}
	l := New(projectDir, "noodle", config.DefaultConfig(), Dependencies{
		Runtimes:   map[string]loopruntime.Runtime{"devin": rt},
		Worktree:   &fakeWorktree{},
		Adapter:    &fakeAdapterRunner{},
		Mise:       &fakeMise{},
		Monitor:    fakeMonitor{},
		Registry:   testLoopRegistry(),
		Now:        time.Now,
		OrdersFile: ordersPath,
	})
	if err := l.loadOrdersState(); err != nil {
		t.Fatalf("loadOrdersState: %v", err)
	}
	if err := l.recoverAdoptedSessions(context.Background()); err != nil {
		t.Fatalf("recoverAdoptedSessions: %v", err)
	}
	cook := l.cooks.adoptedCooks["order-adopted-handle"]
	if cook == nil {
		t.Fatal("adopted session missing first-class recovery handle")
	}
	if cook.session != session {
		t.Fatal("adopted recovery handle does not retain the runtime session handle")
	}
	if cook.dispatchedRuntime != "devin" {
		t.Fatalf("adopted runtime = %q, want devin", cook.dispatchedRuntime)
	}
	if cook.deliveryMode != "remote" || cook.deliveryBranch != "noodle/"+sessionID {
		t.Fatalf("adopted delivery identity = %q %q, want remote noodle/%s", cook.deliveryMode, cook.deliveryBranch, sessionID)
	}
	if cook.worktreePath != filepath.ToSlash(worktreePath) {
		t.Fatalf("adopted worktree path = %q, want %q", cook.worktreePath, filepath.ToSlash(worktreePath))
	}
}

func TestShutdownPreservesAdoptedSessionBeforeTermination(t *testing.T) {
	l, ordersPath := newCancellationInvariantTestLoop(t, "order-shutdown-adopted", 1)
	orderID := "order-shutdown-adopted"
	baselineBeforeTerminate := false
	base := &mockSession{id: "shutdown-adopted-session", status: "running", done: make(chan struct{})}
	session := &shutdownTerminateProbeSession{
		mockSession: base,
		onTerminate: func() {
			orders, err := readOrders(ordersPath)
			if err == nil && len(orders.Orders) > 0 && hasWorktreePreservationMetadata(orders.Orders[0].Stages[0].Extra) {
				baselineBeforeTerminate = true
			}
			base.complete("terminated")
		},
	}
	cook := newCancellationInvariantCook(l, orderID, "order-shutdown-adopted-0-execute", session)
	delete(l.cooks.activeCooksByOrder, orderID)
	l.cooks.adoptedTargets[orderID] = session.ID()
	l.cooks.adoptedSessions = []string{session.ID()}
	l.cooks.adoptedCooks[orderID] = cook

	l.Shutdown()

	if !baselineBeforeTerminate {
		t.Fatal("shutdown terminated adopted session before writing cancellation preservation")
	}
	preservation := readCancellationPreservationForTest(t, ordersPath, orderID, 0)
	if preservation.SessionID != session.ID() || preservation.FailureKind != failureKindCancellation {
		t.Fatalf("incomplete adopted shutdown preservation: %#v", preservation)
	}
}

func TestShutdownPreservesMetadataOnlyAdoptedSessionMapping(t *testing.T) {
	l, ordersPath := newCancellationInvariantTestLoop(t, "order-shutdown-adopted-mapping", 1)
	orderID := "order-shutdown-adopted-mapping"
	sessionID := "shutdown-adopted-mapping-session"
	l.cooks.adoptedTargets[orderID] = sessionID
	l.cooks.adoptedSessions = []string{sessionID}

	l.Shutdown()

	preservation := readCancellationPreservationForTest(t, ordersPath, orderID, 0)
	if preservation.SessionID != sessionID || preservation.FailureKind != failureKindCancellation {
		t.Fatalf("metadata-only adopted shutdown preservation incomplete: %#v", preservation)
	}
	if l.cooks.adoptedCooks[orderID] == nil {
		t.Fatal("shutdown did not materialize adopted recovery handle")
	}
}

func TestShutdownPreservesAdoptedRemoteTombstoneWhenSpawnMetadataCorrupt(t *testing.T) {
	l, ordersPath := newCancellationInvariantTestLoop(t, "order-shutdown-adopted-corrupt", 1)
	sessionID := "shutdown-adopted-corrupt-session"
	sessionDir := filepath.Join(l.runtimeDir, "sessions", sessionID)
	if err := os.MkdirAll(sessionDir, 0o755); err != nil {
		t.Fatalf("mkdir session dir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(sessionDir, "spawn.json"), []byte(`{"runtime":"devin","delivery":`), 0o644); err != nil {
		t.Fatalf("write corrupt spawn metadata: %v", err)
	}
	base := &mockSession{id: sessionID, status: "running", done: make(chan struct{})}
	session := &shutdownTerminateProbeSession{
		mockSession: base,
		onTerminate: func() { base.complete("terminated") },
	}
	cook := newCancellationInvariantCook(l, "order-shutdown-adopted-corrupt", "order-shutdown-adopted-corrupt-0-execute", session)
	cook.stage.Runtime = "devin"
	cook.dispatchedRuntime = "devin"
	delete(l.cooks.activeCooksByOrder, cook.orderID)
	l.cooks.adoptedTargets[cook.orderID] = session.ID()
	l.cooks.adoptedSessions = []string{session.ID()}
	l.cooks.adoptedCooks[cook.orderID] = cook

	l.Shutdown()

	preservation := readCancellationPreservationForTest(t, ordersPath, cook.orderID, 0)
	if preservation.Mode != "remote" || preservation.RemoteBranch != "noodle/"+sessionID {
		t.Fatalf("adopted shutdown tombstone misclassified remote identity: %#v", preservation)
	}
	if !strings.Contains(preservation.MetadataError, "spawn metadata") {
		t.Fatalf("adopted shutdown tombstone missing metadata degradation: %#v", preservation)
	}
	if session.status != "terminated" && session.status != "killed" {
		t.Fatalf("adopted session status = %q, want terminated or killed", session.status)
	}
}
