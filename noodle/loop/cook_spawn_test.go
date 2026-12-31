package loop

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/poteto/noodle/config"
	"github.com/poteto/noodle/dispatcher"
	"github.com/poteto/noodle/internal/failure"
	loopruntime "github.com/poteto/noodle/runtime"
)

func TestDispatchSessionFallsBackToProcess(t *testing.T) {
	tmuxRT := newMockRuntime()
	tmuxRT.dispatchErr = errors.New("tmux runtime unavailable")
	processRT := newMockRuntime()

	cfg := config.DefaultConfig()
	cfg.Runtime.Default = "tmux"

	l := New(t.TempDir(), "noodle", cfg, Dependencies{
		Runtimes: map[string]loopruntime.Runtime{
			"tmux":    tmuxRT,
			"process": processRT,
		},
		Worktree: &fakeWorktree{},
		Adapter:  &fakeAdapterRunner{},
		Mise:     &fakeMise{},
		Monitor:  fakeMonitor{},
		Registry: testLoopRegistry(),
	})

	req := loopruntime.DispatchRequest{
		Name:    "test-cook",
		Prompt:  "do something",
		Runtime: "tmux",
	}

	session, fallback, err := l.dispatchSession(context.Background(), req)
	if err != nil {
		t.Fatalf("dispatchSession should fall back to process, got error: %v", err)
	}
	if session == nil {
		t.Fatal("expected non-nil session")
	}
	if fallback.Class != AgentStartFailureClassFallback {
		t.Fatalf("fallback class = %q, want %q", fallback.Class, AgentStartFailureClassFallback)
	}
	if fallback.Recoverability != failure.FailureRecoverabilityRecoverable {
		t.Fatalf("fallback recoverability = %q, want %q", fallback.Recoverability, failure.FailureRecoverabilityRecoverable)
	}
	if fallback.RequestedRuntime != "tmux" {
		t.Fatalf("fallback requested runtime = %q, want tmux", fallback.RequestedRuntime)
	}
	if fallback.SelectedRuntime != "process" {
		t.Fatalf("fallback selected runtime = %q, want process", fallback.SelectedRuntime)
	}

	tmuxRT.mu.Lock()
	if len(tmuxRT.calls) != 1 {
		tmuxRT.mu.Unlock()
		t.Fatalf("expected 1 dispatch call to tmux runtime, got %d", len(tmuxRT.calls))
	}
	tmuxRT.mu.Unlock()

	processRT.mu.Lock()
	defer processRT.mu.Unlock()
	if len(processRT.calls) != 1 {
		t.Fatalf("expected 1 dispatch call to process runtime, got %d", len(processRT.calls))
	}
	if processRT.calls[0].Runtime != "process" {
		t.Fatalf("expected runtime to be rewritten to process, got %q", processRT.calls[0].Runtime)
	}
}

func TestEnsureWorktreeReusesValidLinkedCheckout(t *testing.T) {
	repo := t.TempDir()
	name := "order-0-factory-issue"
	worktreePath := createLinkedWorktreeForTest(t, repo, name)

	fake := &fakeWorktree{}
	l := New(repo, "noodle", config.DefaultConfig(), Dependencies{
		Runtimes: map[string]loopruntime.Runtime{"process": newMockRuntime()},
		Worktree: fake,
		Adapter:  &fakeAdapterRunner{},
		Mise:     &fakeMise{},
		Monitor:  fakeMonitor{},
		Registry: testLoopRegistry(),
	})

	created, err := l.ensureWorktree(name)
	if err != nil {
		t.Fatalf("ensureWorktree: %v", err)
	}
	if created {
		t.Fatal("ensureWorktree created a replacement for a valid linked checkout")
	}
	if len(fake.created) != 0 {
		t.Fatalf("Create calls = %v, want none", fake.created)
	}
	if _, err := os.Stat(filepath.Join(worktreePath, ".git")); err != nil {
		t.Fatalf("valid worktree was moved or removed: %v", err)
	}
}

func TestEnsureWorktreeQuarantinesInvalidGhostDirectory(t *testing.T) {
	repo := t.TempDir()
	initGitRepoForTest(t, repo)

	name := "order-0-factory-issue"
	ghostPath := filepath.Join(repo, ".worktrees", name)
	if err := os.MkdirAll(filepath.Join(ghostPath, "noodle"), 0o755); err != nil {
		t.Fatalf("mkdir ghost worktree: %v", err)
	}
	if err := os.WriteFile(filepath.Join(ghostPath, "noodle", "README.md"), []byte("ghost\n"), 0o644); err != nil {
		t.Fatalf("write ghost payload: %v", err)
	}

	now := time.Date(2026, 12, 31, 8, 10, 0, 0, time.UTC)
	fake := &fakeWorktree{}
	l := New(repo, "noodle", config.DefaultConfig(), Dependencies{
		Runtimes: map[string]loopruntime.Runtime{"process": newMockRuntime()},
		Worktree: fake,
		Adapter:  &fakeAdapterRunner{},
		Mise:     &fakeMise{},
		Monitor:  fakeMonitor{},
		Registry: testLoopRegistry(),
		Now:      func() time.Time { return now },
	})

	created, err := l.ensureWorktree(name)
	if err != nil {
		t.Fatalf("ensureWorktree: %v", err)
	}
	if !created {
		t.Fatal("ensureWorktree did not create a replacement for an invalid ghost directory")
	}
	if len(fake.created) != 1 || fake.created[0] != name {
		t.Fatalf("Create calls = %v, want [%s]", fake.created, name)
	}
	if _, err := os.Stat(ghostPath); !os.IsNotExist(err) {
		t.Fatalf("ghost path still exists after quarantine, stat err = %v", err)
	}
	quarantined := filepath.Join(repo, ".worktrees", name+".invalid-20261231-081000")
	payload, err := os.ReadFile(filepath.Join(quarantined, "noodle", "README.md"))
	if err != nil {
		t.Fatalf("quarantined ghost payload missing: %v", err)
	}
	if string(payload) != "ghost\n" {
		t.Fatalf("quarantined payload = %q, want ghost content", payload)
	}
}

func TestEnsureWorktreeQuarantinesBrokenGitfileTarget(t *testing.T) {
	repo := t.TempDir()
	initGitRepoForTest(t, repo)

	name := "order-0-factory-issue"
	ghostPath := filepath.Join(repo, ".worktrees", name)
	if err := os.MkdirAll(ghostPath, 0o755); err != nil {
		t.Fatalf("mkdir ghost worktree: %v", err)
	}
	missingTarget := filepath.Join(repo, ".git", "worktrees", "missing")
	if err := os.WriteFile(filepath.Join(ghostPath, ".git"), []byte("gitdir: "+missingTarget), 0o644); err != nil {
		t.Fatalf("write broken gitfile: %v", err)
	}

	now := time.Date(2026, 12, 31, 8, 11, 0, 0, time.UTC)
	fake := &fakeWorktree{}
	l := New(repo, "noodle", config.DefaultConfig(), Dependencies{
		Runtimes: map[string]loopruntime.Runtime{"process": newMockRuntime()},
		Worktree: fake,
		Adapter:  &fakeAdapterRunner{},
		Mise:     &fakeMise{},
		Monitor:  fakeMonitor{},
		Registry: testLoopRegistry(),
		Now:      func() time.Time { return now },
	})

	created, err := l.ensureWorktree(name)
	if err != nil {
		t.Fatalf("ensureWorktree: %v", err)
	}
	if !created {
		t.Fatal("ensureWorktree did not create a replacement for a broken gitfile target")
	}
	quarantined := filepath.Join(repo, ".worktrees", name+".invalid-20261231-081100")
	if _, err := os.Stat(filepath.Join(quarantined, ".git")); err != nil {
		t.Fatalf("broken gitfile was not preserved in quarantine: %v", err)
	}
}

func TestDispatchSessionInvalidRuntimeIsUnrecoverable(t *testing.T) {
	cfg := config.DefaultConfig()
	cfg.Runtime.Default = "tmux"
	processRT := newMockRuntime()

	l := New(t.TempDir(), "noodle", cfg, Dependencies{
		Runtimes: map[string]loopruntime.Runtime{"process": processRT},
		Worktree: &fakeWorktree{},
		Adapter:  &fakeAdapterRunner{},
		Mise:     &fakeMise{},
		Monitor:  fakeMonitor{},
		Registry: testLoopRegistry(),
	})

	req := loopruntime.DispatchRequest{
		Name:    "test-cook",
		Prompt:  "do something",
		Runtime: "tmux",
	}

	_, _, err := l.dispatchSession(context.Background(), req)
	if err == nil {
		t.Fatal("expected error for invalid runtime configuration")
	}
	envelope, ok := asDispatchFailureEnvelope(err)
	if !ok {
		t.Fatalf("error = %T (%v), want DispatchFailureEnvelope", err, err)
	}
	if envelope.Class != AgentStartFailureClassUnrecoverable {
		t.Fatalf("dispatch class = %q, want %q", envelope.Class, AgentStartFailureClassUnrecoverable)
	}
	if envelope.FailureClass != failure.FailureClassAgentStartUnrecoverable {
		t.Fatalf("failure class = %q, want %q", envelope.FailureClass, failure.FailureClassAgentStartUnrecoverable)
	}
	if envelope.Runtime != "tmux" {
		t.Fatalf("runtime = %q, want tmux", envelope.Runtime)
	}

	processRT.mu.Lock()
	defer processRT.mu.Unlock()
	if len(processRT.calls) != 0 {
		t.Fatalf("process runtime should not be called for invalid runtime, got %d call(s)", len(processRT.calls))
	}
}

func TestDispatchSessionProcessStartFailureIsUnrecoverable(t *testing.T) {
	processRT := newMockRuntime()
	processRT.dispatchErr = dispatcher.ProcessStartError{Cause: errors.New("binary missing")}

	l := New(t.TempDir(), "noodle", config.DefaultConfig(), Dependencies{
		Runtimes: map[string]loopruntime.Runtime{"process": processRT},
		Worktree: &fakeWorktree{},
		Adapter:  &fakeAdapterRunner{},
		Mise:     &fakeMise{},
		Monitor:  fakeMonitor{},
		Registry: testLoopRegistry(),
	})

	req := loopruntime.DispatchRequest{
		Name:    "test-cook",
		Prompt:  "do something",
		Runtime: "process",
	}

	_, _, err := l.dispatchSession(context.Background(), req)
	if err == nil {
		t.Fatal("expected process start failure")
	}
	envelope, ok := asDispatchFailureEnvelope(err)
	if !ok {
		t.Fatalf("error = %T (%v), want DispatchFailureEnvelope", err, err)
	}
	if envelope.Class != AgentStartFailureClassUnrecoverable {
		t.Fatalf("dispatch class = %q, want %q", envelope.Class, AgentStartFailureClassUnrecoverable)
	}
	if !loopruntime.IsProcessStartFailure(err) {
		t.Fatalf("error should carry typed process start failure, got %v", err)
	}
}
