package loop

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/poteto/noodle/config"
	loopruntime "github.com/poteto/noodle/runtime"
)

type hookedForceKillSession struct {
	*mockSession
	onForceKill func()
}

func (s *hookedForceKillSession) ForceKill() error {
	if s.onForceKill != nil {
		s.onForceKill()
	}
	return s.mockSession.ForceKill()
}

func newCancellationInvariantTestLoop(t *testing.T, orderID string, stageCount int) (*Loop, string) {
	t.Helper()
	projectDir := t.TempDir()
	runtimeDir := filepath.Join(projectDir, ".noodle")
	ordersPath := filepath.Join(runtimeDir, "orders.json")
	stages := make([]Stage, 0, stageCount)
	for i := 0; i < stageCount; i++ {
		status := StageStatusPending
		if i == 0 {
			status = StageStatusActive
		}
		stages = append(stages, Stage{TaskKey: "execute", Skill: "execute", Status: status})
	}
	if err := writeOrdersAtomic(ordersPath, OrdersFile{Orders: []Order{{
		ID:     orderID,
		Status: OrderStatusActive,
		Stages: stages,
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
	return l, ordersPath
}

func newCancellationInvariantCook(l *Loop, orderID, worktreeName string, session loopruntime.SessionHandle) *cookHandle {
	cook := &cookHandle{
		cookIdentity: cookIdentity{
			orderID:    orderID,
			stageIndex: 0,
			stage:      Stage{TaskKey: "execute", Skill: "execute"},
		},
		worktreeName: worktreeName,
		worktreePath: filepath.Join(l.projectDir, ".worktrees", worktreeName),
		session:      session,
	}
	l.cooks.activeCooksByOrder[orderID] = cook
	return cook
}

func readCancellationPreservationForTest(t *testing.T, ordersPath, orderID string, stageIndex int) worktreePreservation {
	t.Helper()
	orders, err := readOrders(ordersPath)
	if err != nil {
		t.Fatalf("read orders: %v", err)
	}
	for _, order := range orders.Orders {
		if order.ID != orderID || stageIndex >= len(order.Stages) {
			continue
		}
		extra := order.Stages[stageIndex].Extra
		if !hasWorktreePreservationMetadata(extra) {
			t.Fatalf("stage missing cancellation preservation metadata: %#v", extra)
		}
		var preservation worktreePreservation
		if err := json.Unmarshal(extra[worktreePreservationExtraKey], &preservation); err != nil {
			t.Fatalf("decode cancellation preservation: %v", err)
		}
		return preservation
	}
	t.Fatalf("order %q stage %d not found", orderID, stageIndex)
	return worktreePreservation{}
}

func TestCancellationFinalizationPreservesBaselineRemoteHead(t *testing.T) {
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
	base := &mockSession{id: sessionID, status: "running", done: make(chan struct{})}
	session := &hookedForceKillSession{
		mockSession: base,
		onForceKill: func() {
			cmd := exec.Command("git", "--git-dir", remoteDir, "update-ref", "-d", "refs/heads/noodle/cloud-session")
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Errorf("delete remote ref during kill: %v: %s", err, strings.TrimSpace(string(out)))
			}
			_ = exec.Command("git", "-C", projectDir, "update-ref", "-d", "refs/remotes/origin/noodle/cloud-session").Run()
		},
	}
	cook := &cookHandle{
		cookIdentity: cookIdentity{
			orderID:    "order-remote-cancel",
			stageIndex: 0,
			stage:      Stage{TaskKey: "execute", Skill: "execute", Runtime: "devin"},
		},
		worktreeName:      "order-remote-cancel-0-execute",
		worktreePath:      filepath.Join(projectDir, ".worktrees", "order-remote-cancel-0-execute"),
		session:           session,
		dispatchedRuntime: "devin",
	}
	l.cooks.activeCooksByOrder[cook.orderID] = cook

	if err := l.controlStopKill(cook); err != nil {
		t.Fatalf("controlStopKill: %v", err)
	}
	preservation := readCancellationPreservationForTest(t, ordersPath, cook.orderID, 0)
	if preservation.RemoteBranch != "noodle/cloud-session" {
		t.Fatalf("remote branch = %q, want noodle/cloud-session", preservation.RemoteBranch)
	}
	if preservation.RemoteHead != remoteHead {
		t.Fatalf("post-kill finalization erased baseline remote head: got %q, want %q", preservation.RemoteHead, remoteHead)
	}
}

func TestAdoptedCancellationFinalizationRetainsDurableBaselineRemoteHead(t *testing.T) {
	l, ordersPath := newCancellationInvariantTestLoop(t, "order-adopted-remote-cancel", 1)
	orderID := "order-adopted-remote-cancel"
	sessionID := "adopted-cloud-session"
	worktreeName := "order-adopted-remote-cancel-0-execute"
	exactRemoteHead := "0123456789abcdef0123456789abcdef01234567"
	baseline := worktreePreservation{
		OrderID:      orderID,
		StageIndex:   0,
		SessionID:    sessionID,
		WorktreeName: worktreeName,
		WorktreePath: filepath.Join(l.projectDir, ".worktrees", worktreeName),
		Mode:         "remote",
		Branch:       "noodle/" + sessionID,
		RemoteBranch: "noodle/" + sessionID,
		RemoteHead:   exactRemoteHead,
		FailureKind:  failureKindCancellation,
		PreservedAt:  time.Now().UTC(),
	}
	rawBaseline, err := json.Marshal(baseline)
	if err != nil {
		t.Fatalf("marshal baseline preservation: %v", err)
	}
	if err := writeOrdersAtomic(ordersPath, OrdersFile{Orders: []Order{{
		ID:     orderID,
		Status: OrderStatusActive,
		Stages: []Stage{{
			TaskKey: "execute",
			Skill:   "execute",
			Runtime: "devin",
			Status:  StageStatusActive,
			Extra:   map[string]json.RawMessage{worktreePreservationExtraKey: rawBaseline},
		}},
	}}}); err != nil {
		t.Fatalf("write orders with baseline preservation: %v", err)
	}

	cook, processable, err := l.buildAdoptedCook(orderID, sessionID, "killed")
	if err != nil {
		t.Fatalf("buildAdoptedCook: %v", err)
	}
	if !processable {
		t.Fatal("adopted cancellation cook was not processable")
	}
	if err := l.finalizeCancellationPreservation(cook); err != nil {
		t.Fatalf("finalizeCancellationPreservation: %v", err)
	}
	preservation := readCancellationPreservationForTest(t, ordersPath, orderID, 0)
	if preservation.RemoteHead != exactRemoteHead {
		t.Fatalf("adopted finalization erased durable baseline remote head: got %q, want %q", preservation.RemoteHead, exactRemoteHead)
	}
}

func TestControlStopKillCorruptSpawnMetadataFailsBeforeKill(t *testing.T) {
	l, _ := newCancellationInvariantTestLoop(t, "order-corrupt-metadata", 1)
	sessionID := "corrupt-cloud-session"
	sessionDir := filepath.Join(l.runtimeDir, "sessions", sessionID)
	if err := os.MkdirAll(sessionDir, 0o755); err != nil {
		t.Fatalf("mkdir session dir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(sessionDir, "spawn.json"), []byte(`{"runtime":"devin","delivery":`), 0o644); err != nil {
		t.Fatalf("write corrupt spawn metadata: %v", err)
	}
	session := &mockSession{id: sessionID, status: "running", done: make(chan struct{})}
	cook := newCancellationInvariantCook(l, "order-corrupt-metadata", "order-corrupt-metadata-0-execute", session)
	cook.stage.Runtime = "devin"
	cook.dispatchedRuntime = "devin"

	err := l.controlStopKill(cook)
	if err == nil {
		t.Fatal("corrupt spawn metadata cancellation succeeded instead of failing closed")
	}
	if !strings.Contains(err.Error(), "spawn metadata") {
		t.Fatalf("error = %q, want spawn metadata context", err.Error())
	}
	if session.status == "killed" {
		t.Fatal("session was killed despite unreadable remote delivery metadata")
	}
	if _, active := l.cooks.activeCooksByOrder[cook.orderID]; !active {
		t.Fatal("failed-closed cancellation dropped the active recovery handle")
	}
}

func TestControlStopKillUsesRuntimeDeliveryBranchWhenOlderSpawnMetadataOmitsIt(t *testing.T) {
	l, ordersPath := newCancellationInvariantTestLoop(t, "order-older-remote-metadata", 1)
	sessionID := "older-cloud-session"
	sessionDir := filepath.Join(l.runtimeDir, "sessions", sessionID)
	if err := os.MkdirAll(sessionDir, 0o755); err != nil {
		t.Fatalf("mkdir session dir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(sessionDir, "spawn.json"), []byte(`{"session_id":"older-cloud-session","runtime":"devin"}`), 0o644); err != nil {
		t.Fatalf("write older spawn metadata: %v", err)
	}
	session := &mockSession{id: sessionID, status: "running", done: make(chan struct{})}
	cook := newCancellationInvariantCook(l, "order-older-remote-metadata", "order-older-remote-metadata-0-execute", session)
	cook.stage.Runtime = "devin"
	cook.dispatchedRuntime = "devin"

	if err := l.controlStopKill(cook); err != nil {
		t.Fatalf("controlStopKill: %v", err)
	}
	preservation := readCancellationPreservationForTest(t, ordersPath, cook.orderID, 0)
	if preservation.Mode != "remote" || preservation.RemoteBranch != "noodle/"+sessionID {
		t.Fatalf("older remote metadata downgraded cancellation identity: %#v", preservation)
	}
}

func TestControlKillWritesPreKillCancellationBaseline(t *testing.T) {
	l, ordersPath := newCancellationInvariantTestLoop(t, "order-control-kill", 1)
	orderID := "order-control-kill"
	worktreeName := "order-control-kill-0-execute"
	base := &mockSession{id: "control-kill-session", status: "running", done: make(chan struct{})}
	sawBaseline := false
	session := &hookedForceKillSession{
		mockSession: base,
		onForceKill: func() {
			orders, err := readOrders(ordersPath)
			if err != nil {
				t.Errorf("read orders during kill: %v", err)
				return
			}
			if len(orders.Orders) > 0 && hasWorktreePreservationMetadata(orders.Orders[0].Stages[0].Extra) {
				sawBaseline = true
			}
		},
	}
	newCancellationInvariantCook(l, orderID, worktreeName, session)

	if err := l.controlKill(worktreeName); err != nil {
		t.Fatalf("controlKill: %v", err)
	}
	if !sawBaseline {
		t.Fatal("control kill force-killed before writing durable cancellation baseline")
	}
	preservation := readCancellationPreservationForTest(t, ordersPath, orderID, 0)
	if preservation.SessionID != session.ID() || preservation.FailureKind != failureKindCancellation {
		t.Fatalf("incomplete control kill preservation: %#v", preservation)
	}
}

func TestShutdownForceKillWritesCancellationBaseline(t *testing.T) {
	l, ordersPath := newCancellationInvariantTestLoop(t, "order-shutdown-kill", 1)
	orderID := "order-shutdown-kill"
	session := &mockSession{id: "shutdown-kill-session", status: "running", done: make(chan struct{})}
	cook := newCancellationInvariantCook(l, orderID, "order-shutdown-kill-0-execute", session)

	if err := l.forceKillCookDuringShutdown(cook); err != nil {
		t.Fatalf("forceKillCookDuringShutdown: %v", err)
	}
	if session.status != "killed" {
		t.Fatalf("session status = %q, want killed", session.status)
	}
	preservation := readCancellationPreservationForTest(t, ordersPath, orderID, 0)
	if preservation.SessionID != session.ID() || preservation.FailureKind != failureKindCancellation {
		t.Fatalf("incomplete shutdown cancellation preservation: %#v", preservation)
	}
}

func TestShutdownCorruptSpawnMetadataPreservesRemoteTombstoneBeforeKill(t *testing.T) {
	l, ordersPath := newCancellationInvariantTestLoop(t, "order-shutdown-corrupt-metadata", 1)
	sessionID := "shutdown-corrupt-cloud-session"
	sessionDir := filepath.Join(l.runtimeDir, "sessions", sessionID)
	if err := os.MkdirAll(sessionDir, 0o755); err != nil {
		t.Fatalf("mkdir session dir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(sessionDir, "spawn.json"), []byte(`{"runtime":"devin","delivery":`), 0o644); err != nil {
		t.Fatalf("write corrupt spawn metadata: %v", err)
	}
	session := &mockSession{id: sessionID, status: "running", done: make(chan struct{})}
	cook := newCancellationInvariantCook(l, "order-shutdown-corrupt-metadata", "order-shutdown-corrupt-metadata-0-execute", session)
	cook.stage.Runtime = "devin"
	cook.dispatchedRuntime = "devin"

	if err := l.forceKillCookDuringShutdown(cook); err != nil {
		t.Fatalf("forceKillCookDuringShutdown: %v", err)
	}
	if session.status != "killed" {
		t.Fatalf("session status = %q, want killed", session.status)
	}
	preservation := readCancellationPreservationForTest(t, ordersPath, cook.orderID, 0)
	if preservation.Mode != "remote" || preservation.RemoteBranch != "noodle/"+sessionID {
		t.Fatalf("shutdown tombstone misclassified remote identity: %#v", preservation)
	}
	if !strings.Contains(preservation.MetadataError, "spawn metadata") {
		t.Fatalf("shutdown tombstone missing metadata degradation: %#v", preservation)
	}
}

func TestSteerRespawnWritesPreKillCancellationBaseline(t *testing.T) {
	rt := newMockRuntime()
	l := newSteerTestLoop(t, rt)
	ordersPath := filepath.Join(l.runtimeDir, "orders.json")
	if err := writeOrdersAtomic(ordersPath, OrdersFile{Orders: []Order{{
		ID:     "order-steer-kill",
		Status: OrderStatusActive,
		Stages: []Stage{{TaskKey: "execute", Skill: "execute", Status: StageStatusActive}},
	}}}); err != nil {
		t.Fatalf("write orders: %v", err)
	}

	sess := &mockSession{id: "steer-kill-session", status: "running", done: make(chan struct{})}
	l.cooks.activeCooksByOrder["order-steer-kill"] = &cookHandle{
		cookIdentity: cookIdentity{
			orderID: "order-steer-kill",
			stage:   Stage{TaskKey: "execute", Skill: "execute", Prompt: "original", Provider: "claude", Model: "claude-sonnet-4-6"},
		},
		session:      sess,
		worktreeName: "order-steer-kill-0-execute",
		worktreePath: filepath.Join(l.projectDir, ".worktrees", "order-steer-kill-0-execute"),
		orderStatus:  OrderStatusActive,
	}

	if err := l.steer("order-steer-kill-0-execute", "new direction"); err != nil {
		t.Fatalf("steer: %v", err)
	}
	if sess.status != "killed" {
		t.Fatalf("session status = %q, want killed", sess.status)
	}
	preservation := readCancellationPreservationForTest(t, ordersPath, "order-steer-kill", 0)
	if preservation.SessionID != sess.ID() || preservation.FailureKind != failureKindCancellation {
		t.Fatalf("incomplete steer-respawn cancellation preservation: %#v", preservation)
	}
}

func TestControlAdvancePreservesActiveCookBeforeKill(t *testing.T) {
	l, ordersPath := newCancellationInvariantTestLoop(t, "order-advance-kill", 2)
	orderID := "order-advance-kill"
	session := &mockSession{id: "advance-kill-session", status: "running", done: make(chan struct{})}
	newCancellationInvariantCook(l, orderID, "order-advance-kill-0-execute", session)

	if err := l.controlAdvance(orderID); err != nil {
		t.Fatalf("controlAdvance: %v", err)
	}
	if session.status != "killed" {
		t.Fatalf("session status = %q, want killed", session.status)
	}
	preservation := readCancellationPreservationForTest(t, ordersPath, orderID, 0)
	if preservation.SessionID != session.ID() || preservation.FailureKind != failureKindCancellation {
		t.Fatalf("incomplete advance cancellation preservation: %#v", preservation)
	}
}
