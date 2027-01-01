package dispatcher

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestCheckSubagentAllowanceDeniesAfterMax(t *testing.T) {
	statePath := filepath.Join(t.TempDir(), "session", "subagent-count.json")

	for i := 1; i <= 2; i++ {
		allowed, count, err := CheckSubagentAllowance(statePath, 2)
		if err != nil {
			t.Fatalf("allowance %d: %v", i, err)
		}
		if !allowed || count != i {
			t.Fatalf("spawn %d = allowed %v count %d, want allowed", i, allowed, count)
		}
	}

	allowed, count, err := CheckSubagentAllowance(statePath, 2)
	if err != nil {
		t.Fatalf("denied allowance: %v", err)
	}
	if allowed || count != 2 {
		t.Fatalf("third spawn = allowed %v count %d, want denied at 2", allowed, count)
	}
}

func TestCheckSubagentAllowanceDeniesWhenZero(t *testing.T) {
	statePath := filepath.Join(t.TempDir(), "subagent-count.json")
	allowed, count, err := CheckSubagentAllowance(statePath, 0)
	if err != nil {
		t.Fatalf("allowance at zero cap: %v", err)
	}
	if allowed || count != 0 {
		t.Fatalf("spawn at zero cap = allowed %v count %d, want denied", allowed, count)
	}
	if _, err := os.Stat(statePath); !os.IsNotExist(err) {
		t.Fatal("denied spawn should not create a counter file")
	}
}

func TestCheckSubagentAllowanceAllowsExactlyOnceAtCapOne(t *testing.T) {
	statePath := filepath.Join(t.TempDir(), "subagent-count.json")
	allowed, count, err := CheckSubagentAllowance(statePath, 1)
	if err != nil || !allowed || count != 1 {
		t.Fatalf("first spawn = allowed %v count %d err %v, want allowed at 1", allowed, count, err)
	}
	allowed, count, err = CheckSubagentAllowance(statePath, 1)
	if err != nil || allowed || count != 1 {
		t.Fatalf("second spawn = allowed %v count %d err %v, want denied at 1", allowed, count, err)
	}
}

func TestCheckSubagentAllowanceCountsAtomically(t *testing.T) {
	statePath := filepath.Join(t.TempDir(), "subagent-count.json")
	const workers = 8
	allowed := make(chan bool, workers)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ok, _, err := CheckSubagentAllowance(statePath, 3)
			if err != nil {
				t.Errorf("allowance: %v", err)
				return
			}
			allowed <- ok
		}()
	}
	wg.Wait()
	close(allowed)
	grants := 0
	for ok := range allowed {
		if ok {
			grants++
		}
	}
	if grants != 3 {
		t.Fatalf("concurrent grants = %d, want exactly 3", grants)
	}
}

func TestRunSubagentGateReportsDenial(t *testing.T) {
	statePath := filepath.Join(t.TempDir(), "subagent-count.json")
	if _, _, err := CheckSubagentAllowance(statePath, 1); err != nil {
		t.Fatalf("seed counter: %v", err)
	}

	allowed, reason, err := RunSubagentGate(
		strings.NewReader(`{"tool_name":"run_subagent","tool_input":{}}`),
		statePath,
		1,
	)
	if err != nil {
		t.Fatalf("RunSubagentGate: %v", err)
	}
	if allowed || !strings.Contains(reason, "at most 1") {
		t.Fatalf("gate = allowed %v reason %q, want denial with the cap", allowed, reason)
	}
}

func TestInstallSubagentGateHookCreatesAndPreservesConfig(t *testing.T) {
	worktree := t.TempDir()
	devinDir := filepath.Join(worktree, ".devin")
	if err := os.MkdirAll(devinDir, 0o755); err != nil {
		t.Fatalf("mkdir .devin: %v", err)
	}
	hooksPath := filepath.Join(devinDir, "hooks.v1.json")
	existing := `{"PostToolUse":[{"matcher":"exec","hooks":[{"type":"command","command":"./audit.sh"}]}]}`
	if err := os.WriteFile(hooksPath, []byte(existing), 0o644); err != nil {
		t.Fatalf("seed hooks file: %v", err)
	}

	command := SubagentGateCommand("C:\\tools\\noodle.exe", SubagentGateStatePath("C:\\sess"), 4)
	if err := InstallSubagentGateHook(worktree, command); err != nil {
		t.Fatalf("install hook: %v", err)
	}
	// Reinstall to prove idempotence.
	if err := InstallSubagentGateHook(worktree, command); err != nil {
		t.Fatalf("reinstall hook: %v", err)
	}

	data, err := os.ReadFile(hooksPath)
	if err != nil {
		t.Fatalf("read hooks file: %v", err)
	}
	var parsed struct {
		PreToolUse  []devinHookMatcher `json:"PreToolUse"`
		PostToolUse []devinHookMatcher `json:"PostToolUse"`
	}
	if err := json.Unmarshal(data, &parsed); err != nil {
		t.Fatalf("parse hooks file: %v", err)
	}
	if len(parsed.PostToolUse) != 1 || parsed.PostToolUse[0].Hooks[0].Command != "./audit.sh" {
		t.Fatalf("existing PostToolUse hook lost: %s", data)
	}
	if len(parsed.PreToolUse) != 1 {
		t.Fatalf("PreToolUse groups = %d, want 1", len(parsed.PreToolUse))
	}
	group := parsed.PreToolUse[0]
	if len(group.Hooks) != 1 {
		t.Fatalf("gate hooks = %d after reinstall, want 1", len(group.Hooks))
	}
	if group.Hooks[0].Command != command || !strings.Contains(command, "--max 4") {
		t.Fatalf("hook command = %q", group.Hooks[0].Command)
	}
}
