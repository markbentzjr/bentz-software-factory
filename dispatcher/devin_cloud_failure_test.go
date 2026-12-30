package dispatcher

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/markbentzjr/noodle/devinapi"
	"github.com/markbentzjr/noodle/parse"
)

func TestDevinCloudCreateSessionErrorSkipsRemoteTerminate(t *testing.T) {
	worktreePath := setupLinkedDevinCloudWorktree(t)
	createErr := errors.New("devin cloud create unavailable")
	api := &fakeDevinCloudAPI{createErr: createErr}
	dispatcher := newDevinCloudTestDispatcher(t, api, filepath.Join(t.TempDir(), ".noodle"))
	var deletedBranches []string
	dispatcher.deleteBranch = func(_ context.Context, _ string, branch string) error {
		deletedBranches = append(deletedBranches, branch)
		return nil
	}

	session, err := dispatcher.Dispatch(context.Background(), devinCloudDispatchRequest(worktreePath))
	if err == nil {
		t.Fatal("Dispatch should return the create session error")
	}
	if !errors.Is(err, createErr) {
		t.Fatalf("Dispatch error = %v, want wrapped create error %v", err, createErr)
	}
	if session != nil {
		t.Fatalf("session = %#v, want nil after create failure", session)
	}

	api.mu.Lock()
	createCount := len(api.createRequests)
	terminateCalls := append([]bool(nil), api.terminateCalls...)
	api.mu.Unlock()
	if createCount != 1 {
		t.Fatalf("create request count = %d, want 1", createCount)
	}
	if len(terminateCalls) != 0 {
		t.Fatalf("terminate calls = %#v, want none after create failure", terminateCalls)
	}
	if len(deletedBranches) != 1 || !strings.HasPrefix(deletedBranches[0], "noodle/base/") {
		t.Fatalf("deleted base branches = %#v, want one noodle/base branch", deletedBranches)
	}
}

func TestDevinCloudForceKillArchivesAndReportsKilledOnTerminateError(t *testing.T) {
	worktreePath := setupLinkedDevinCloudWorktree(t)
	terminateErr := errors.New("devin cloud terminate unavailable")
	api := &fakeDevinCloudAPI{
		createSession: devinCloudTestSession("devin-remote", devinapi.SessionStatusNew, ""),
		sessionScript: []devinapi.Session{
			devinCloudTestSession("devin-remote", devinapi.SessionStatusRunning, devinapi.SessionStatusDetailWorking),
		},
		terminateErr: terminateErr,
	}
	dispatcher := newDevinCloudTestDispatcher(t, api, filepath.Join(t.TempDir(), ".noodle"))

	session, err := dispatcher.Dispatch(context.Background(), devinCloudDispatchRequest(worktreePath))
	if err != nil {
		t.Fatalf("Dispatch: %v", err)
	}
	if err := session.ForceKill(); !errors.Is(err, terminateErr) {
		t.Fatalf("ForceKill error = %v, want wrapped terminate error %v", err, terminateErr)
	}

	waitForDevinCloudDone(t, session)
	if outcome := session.Outcome(); outcome.Status != StatusKilled {
		t.Fatalf("outcome = %#v, want killed", outcome)
	}

	api.mu.Lock()
	terminateCalls := append([]bool(nil), api.terminateCalls...)
	api.mu.Unlock()
	if len(terminateCalls) != 1 {
		t.Fatalf("terminate calls = %#v, want one call", terminateCalls)
	}
	if !terminateCalls[0] {
		t.Fatal("ForceKill should terminate the remote session with archive=true")
	}
}

func TestDevinCloudPrepareFailureAfterPushDeletesBaseBranch(t *testing.T) {
	worktreePath := setupLinkedDevinCloudWorktree(t)
	api := &fakeDevinCloudAPI{createSession: devinCloudTestSession("devin-remote", devinapi.SessionStatusNew, "")}
	runtimeDir := filepath.Join(t.TempDir(), ".noodle")
	if err := os.MkdirAll(runtimeDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(runtimeDir, "sessions"), []byte("not a directory"), 0o644); err != nil {
		t.Fatal(err)
	}
	dispatcher := newDevinCloudTestDispatcher(t, api, runtimeDir)
	var deletedBranches []string
	dispatcher.deleteBranch = func(_ context.Context, _ string, branch string) error {
		deletedBranches = append(deletedBranches, branch)
		return nil
	}

	session, err := dispatcher.Dispatch(context.Background(), devinCloudDispatchRequest(worktreePath))
	if err == nil {
		t.Fatal("Dispatch should return the preparation error")
	}
	if session != nil {
		t.Fatalf("session = %#v, want nil after preparation failure", session)
	}
	if len(deletedBranches) != 1 || !strings.HasPrefix(deletedBranches[0], "noodle/base/") {
		t.Fatalf("deleted base branches = %#v, want one noodle/base branch", deletedBranches)
	}
	api.mu.Lock()
	createCount := len(api.createRequests)
	api.mu.Unlock()
	if createCount != 0 {
		t.Fatalf("create request count = %d, want 0", createCount)
	}
}

func TestDevinCloudCreateFailureCleanupErrorIsWarningOnly(t *testing.T) {
	worktreePath := setupLinkedDevinCloudWorktree(t)
	createErr := errors.New("devin cloud create unavailable")
	cleanupErr := errors.New("remote delete unavailable")
	api := &fakeDevinCloudAPI{createErr: createErr}
	dispatcher := newDevinCloudTestDispatcher(t, api, filepath.Join(t.TempDir(), ".noodle"))
	deleteCalls := 0
	dispatcher.deleteBranch = func(context.Context, string, string) error {
		deleteCalls++
		return cleanupErr
	}

	session, err := dispatcher.Dispatch(context.Background(), devinCloudDispatchRequest(worktreePath))
	if err == nil {
		t.Fatal("Dispatch should return the create session error")
	}
	if !errors.Is(err, createErr) {
		t.Fatalf("Dispatch error = %v, want wrapped create error %v", err, createErr)
	}
	if !strings.Contains(err.Error(), "warning: cleanup devin cloud base branch") || !strings.Contains(err.Error(), cleanupErr.Error()) {
		t.Fatalf("Dispatch error = %v, want cleanup failure surfaced as warning", err)
	}
	if session != nil {
		t.Fatalf("session = %#v, want nil after create failure", session)
	}
	if deleteCalls != 1 {
		t.Fatalf("base branch delete calls = %d, want 1", deleteCalls)
	}
}

func TestWriteSyncResultDoesNotDowngradeBranchToNone(t *testing.T) {
	runtimeDir := t.TempDir()
	sessionID := "cloud-sync-persistence"
	sessionDir := filepath.Join(runtimeDir, "sessions", sessionID)
	if err := os.MkdirAll(sessionDir, 0o755); err != nil {
		t.Fatal(err)
	}
	spawnPath := filepath.Join(sessionDir, "spawn.json")
	if err := os.WriteFile(spawnPath, []byte(`{"session_id":"cloud-sync-persistence","sync":{"type":"branch","branch":"noodle/cloud-sync-persistence"}}`), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := writeSyncResult(runtimeDir, sessionID, SyncResult{Type: SyncResultTypeNone}); err != nil {
		t.Fatalf("write none sync result: %v", err)
	}
	syncResult := readDevinCloudSpawnSyncResult(t, runtimeDir, sessionID)
	if syncResult.Type != SyncResultTypeBranch || syncResult.Branch != "noodle/cloud-sync-persistence" {
		t.Fatalf("sync result = %#v, want branch result preserved", syncResult)
	}
}

func TestWriteSyncResultConcurrentNoneCannotDowngradeBranch(t *testing.T) {
	runtimeDir := t.TempDir()
	sessionID := "cloud-sync-concurrent"
	sessionDir := filepath.Join(runtimeDir, "sessions", sessionID)
	if err := os.MkdirAll(sessionDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sessionDir, "spawn.json"), []byte(`{"session_id":"cloud-sync-concurrent"}`), 0o644); err != nil {
		t.Fatal(err)
	}

	const writers = 24
	errs := make(chan error, writers)
	var wg sync.WaitGroup
	for i := 0; i < writers; i++ {
		result := SyncResult{Type: SyncResultTypeNone}
		if i == writers/2 {
			result = SyncResult{Type: SyncResultTypeBranch, Branch: "noodle/cloud-sync-concurrent"}
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs <- writeSyncResult(runtimeDir, sessionID, result)
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("write sync result: %v", err)
		}
	}
	syncResult := readDevinCloudSpawnSyncResult(t, runtimeDir, sessionID)
	if syncResult.Type != SyncResultTypeBranch || syncResult.Branch != "noodle/cloud-sync-concurrent" {
		t.Fatalf("sync result = %#v, want concurrent branch result preserved", syncResult)
	}
}

func TestDevinCloudBranchVerificationFailureConvertsCompletionToFailed(t *testing.T) {
	worktreePath := setupLinkedDevinCloudWorktree(t)
	api := &fakeDevinCloudAPI{
		createSession: devinCloudTestSession("devin-remote", devinapi.SessionStatusNew, ""),
		sessionScript: []devinapi.Session{
			devinCloudTestSession("devin-remote", devinapi.SessionStatusExit, devinapi.SessionStatusDetailFinished),
		},
	}
	runtimeDir := filepath.Join(t.TempDir(), ".noodle")
	dispatcher := newDevinCloudTestDispatcher(t, api, runtimeDir)
	dispatcher.remoteBranchExists = func(context.Context, string, string) (bool, error) {
		return false, errors.New("ls-remote unavailable")
	}

	session, err := dispatcher.Dispatch(context.Background(), devinCloudDispatchRequest(worktreePath))
	if err != nil {
		t.Fatalf("Dispatch: %v", err)
	}
	waitForDevinCloudDone(t, session)
	if outcome := session.Outcome(); outcome.Status != StatusFailed {
		t.Fatalf("outcome = %#v, want failed after branch verification error", outcome)
	}
	if syncResult := readDevinCloudSpawnSyncResult(t, runtimeDir, session.ID()); syncResult.Type == SyncResultTypeBranch {
		t.Fatalf("sync result = %#v, want no branch result after verification failure", syncResult)
	}
	canonicalEvents := readDevinCloudCanonicalEvents(t, runtimeDir, session.ID())
	foundTerminalError := false
	for _, canonical := range canonicalEvents {
		if canonical.Type == parse.EventError && canonical.Terminal && strings.Contains(canonical.Message, "verify devin cloud delivery branch") && strings.Contains(canonical.Message, "ls-remote unavailable") {
			foundTerminalError = true
		}
	}
	if !foundTerminalError {
		t.Fatalf("canonical events missing terminal branch verification error: %#v", canonicalEvents)
	}
}

func TestDevinCloudFailedTerminalWritesNoneWithoutCheckingDeliveryBranch(t *testing.T) {
	worktreePath := setupLinkedDevinCloudWorktree(t)
	api := &fakeDevinCloudAPI{
		createSession: devinCloudTestSession("devin-remote", devinapi.SessionStatusNew, ""),
		sessionScript: []devinapi.Session{
			devinCloudTestSession("devin-remote", devinapi.SessionStatusError, devinapi.SessionStatusDetailOutOfCredits),
		},
	}
	runtimeDir := filepath.Join(t.TempDir(), ".noodle")
	dispatcher := newDevinCloudTestDispatcher(t, api, runtimeDir)
	var branchChecks atomic.Int32
	dispatcher.remoteBranchExists = func(context.Context, string, string) (bool, error) {
		branchChecks.Add(1)
		return true, nil
	}

	session, err := dispatcher.Dispatch(context.Background(), devinCloudDispatchRequest(worktreePath))
	if err != nil {
		t.Fatalf("Dispatch: %v", err)
	}
	waitForDevinCloudDone(t, session)
	if outcome := session.Outcome(); outcome.Status != StatusFailed {
		t.Fatalf("outcome = %#v, want failed", outcome)
	}
	if got := branchChecks.Load(); got != 0 {
		t.Fatalf("remote branch checks = %d, want 0 for failed terminal", got)
	}
	if syncResult := readDevinCloudSpawnSyncResult(t, runtimeDir, session.ID()); syncResult.Type != SyncResultTypeNone || syncResult.Branch != "" {
		t.Fatalf("sync result = %#v, want explicit none for failed terminal", syncResult)
	}
}

func TestDevinCloudNoRemoteBranchWritesNoneSyncResult(t *testing.T) {
	worktreePath := setupLinkedDevinCloudWorktree(t)
	api := &fakeDevinCloudAPI{
		createSession: devinCloudTestSession("devin-remote", devinapi.SessionStatusNew, ""),
		sessionScript: []devinapi.Session{
			devinCloudTestSession("devin-remote", devinapi.SessionStatusExit, devinapi.SessionStatusDetailFinished),
		},
	}
	runtimeDir := filepath.Join(t.TempDir(), ".noodle")
	dispatcher := newDevinCloudTestDispatcher(t, api, runtimeDir)

	var branchChecks atomic.Int32
	var checkedBranch atomic.Value
	dispatcher.remoteBranchExists = func(_ context.Context, _ string, branch string) (bool, error) {
		branchChecks.Add(1)
		checkedBranch.Store(branch)
		return false, nil
	}

	session, err := dispatcher.Dispatch(context.Background(), devinCloudDispatchRequest(worktreePath))
	if err != nil {
		t.Fatalf("Dispatch: %v", err)
	}
	waitForDevinCloudDone(t, session)
	if outcome := session.Outcome(); outcome.Status != StatusCompleted {
		t.Fatalf("outcome = %#v, want completed", outcome)
	}

	if got := branchChecks.Load(); got != 1 {
		t.Fatalf("remote branch checks = %d, want 1", got)
	}
	branch, ok := checkedBranch.Load().(string)
	if !ok || branch == "" {
		t.Fatalf("checked branch = %#v, want non-empty branch", checkedBranch.Load())
	}

	spawnPayload, err := os.ReadFile(filepath.Join(runtimeDir, "sessions", session.ID(), "spawn.json"))
	if err != nil {
		t.Fatalf("read spawn metadata: %v", err)
	}
	var spawn struct {
		Sync SyncResult `json:"sync"`
	}
	if err := json.Unmarshal(spawnPayload, &spawn); err != nil {
		t.Fatalf("parse spawn metadata: %v", err)
	}
	if spawn.Sync.Type != SyncResultTypeNone {
		t.Fatalf("sync result = %#v, want type %q", spawn.Sync, SyncResultTypeNone)
	}
	if spawn.Sync.Branch != "" {
		t.Fatalf("sync result branch = %q, want empty when remote branch is absent", spawn.Sync.Branch)
	}

	metadataPayload, err := os.ReadFile(filepath.Join(runtimeDir, "sessions", session.ID(), "devin.json"))
	if err != nil {
		t.Fatalf("read devin metadata: %v", err)
	}
	var metadata devinMetadata
	if err := json.Unmarshal(metadataPayload, &metadata); err != nil {
		t.Fatalf("parse devin metadata: %v", err)
	}
	if branch != metadata.SyncBranch {
		t.Fatalf("checked branch = %q, want sync branch %q", branch, metadata.SyncBranch)
	}
}
