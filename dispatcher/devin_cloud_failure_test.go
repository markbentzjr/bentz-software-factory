package dispatcher

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/markbentzjr/noodle/devinapi"
)

func TestDevinCloudCreateSessionErrorSkipsRemoteTerminate(t *testing.T) {
	worktreePath := setupLinkedDevinCloudWorktree(t)
	createErr := errors.New("devin cloud create unavailable")
	api := &fakeDevinCloudAPI{createErr: createErr}
	dispatcher := newDevinCloudTestDispatcher(t, api, filepath.Join(t.TempDir(), ".noodle"))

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
