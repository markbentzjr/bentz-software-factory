package dispatcher

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/poteto/noodle/internal/filex"
	"github.com/poteto/noodle/internal/lockfile"
	"github.com/poteto/noodle/internal/subagentgate"
)

// Subagent-gate enforcement for Devin sessions.
//
// Devin CLI loads project-local lifecycle hooks from `.devin/hooks.v1.json`
// (PreToolUse command hooks; exit code 2 blocks the tool call). Dispatch
// installs a managed hook entry that runs `noodle subagent-gate`, which counts
// spawns atomically in the Noodle session directory and denies the call once
// the profile's max_subagents budget is spent.

const (
	subagentCountLockSuffix  = ".lock"
	subagentGateLockWait     = 50 * time.Millisecond
	subagentGateLockDeadline = 10 * time.Second
)

// SubagentGateCommand builds the shell command the Devin hook invokes.
func SubagentGateCommand(statePath string, maxSubagents int) string {
	return subagentgate.Command(statePath, maxSubagents)
}

// SubagentGateStatePath returns the counter file inside the session directory.
func SubagentGateStatePath(sessionDir string) string {
	return subagentgate.StatePath(sessionDir)
}

// InstallSubagentGateHook merges the managed PreToolUse hook into
// worktreePath/.devin/hooks.v1.json without overwriting existing config:
// unknown top-level keys and foreign hook entries are preserved.
func InstallSubagentGateHook(worktreePath, command, statePath string) error {
	return subagentgate.Install(worktreePath, command, statePath)
}

// CheckSubagentAllowance atomically claims one subagent spawn against the
// counter file at statePath. It reports whether the spawn is allowed and how
// many spawns have been claimed. The claim is only recorded when allowed.
// A cap of 0 means no subagents may spawn.
func CheckSubagentAllowance(statePath string, maxSubagents int) (bool, int, error) {
	if maxSubagents <= 0 {
		return false, 0, nil
	}
	if err := os.MkdirAll(filepath.Dir(statePath), 0o755); err != nil {
		return false, 0, fmt.Errorf("create counter directory: %w", err)
	}
	unlock, err := acquireGateLock(statePath + subagentCountLockSuffix)
	if err != nil {
		return false, 0, err
	}
	defer unlock()

	count := 0
	data, err := os.ReadFile(statePath)
	switch {
	case err == nil:
		var state struct {
			Count int `json:"count"`
		}
		if err := json.Unmarshal(data, &state); err != nil {
			return false, 0, fmt.Errorf("parse subagent counter: %w", err)
		}
		count = state.Count
	case !os.IsNotExist(err):
		return false, 0, fmt.Errorf("read subagent counter: %w", err)
	}

	if count >= maxSubagents {
		return false, count, nil
	}
	count++
	payload, err := json.Marshal(map[string]int{"count": count})
	if err != nil {
		return false, count, fmt.Errorf("encode subagent counter: %w", err)
	}
	if err := filex.WriteFileAtomic(statePath, payload); err != nil {
		return false, count, fmt.Errorf("write subagent counter: %w", err)
	}
	return true, count, nil
}

// acquireGateLock takes a cross-platform kernel-backed advisory lock,
// retrying until the deadline. The OS releases it if a gate process crashes,
// so there is no stale-lock recovery window.
func acquireGateLock(lockPath string) (func(), error) {
	deadline := time.Now().Add(subagentGateLockDeadline)
	for {
		lock, err := lockfile.TryLock(lockPath)
		if err == nil {
			return func() { _ = lock.Close() }, nil
		}
		var alreadyLocked *lockfile.AlreadyLockedError
		if !errors.As(err, &alreadyLocked) {
			return nil, fmt.Errorf("acquire subagent counter lock: %w", err)
		}
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("acquire subagent counter lock: timed out")
		}
		time.Sleep(subagentGateLockWait)
	}
}

// RunSubagentGate is the hook entrypoint invoked as
// `noodle subagent-gate --state64 <hex> --max <n>`. It consumes the PreToolUse
// payload on stdin and returns whether the spawn may proceed along with the
// message to show the agent when it may not. callerSessionID discriminates
// hooks when multiple live sessions share one checkout: every hook runs, but
// only the hook owned by the calling session claims budget.
func RunSubagentGate(stdin io.Reader, statePath string, maxSubagents int, callerSessionID string) (allowed bool, reason string, err error) {
	// The hook payload is informational for the gate; drain it so callers that
	// stream stdin do not deadlock.
	_, _ = io.Copy(io.Discard, stdin)

	ownerSessionID := filepath.Base(filepath.Dir(statePath))
	if callerSessionID == "" {
		return true, "", nil
	}
	if callerSessionID != ownerSessionID {
		return true, "", nil
	}

	allowed, count, err := CheckSubagentAllowance(statePath, maxSubagents)
	if err != nil {
		return false, "", err
	}
	if !allowed {
		return false, fmt.Sprintf(
			"subagent spawn denied: this profile allows at most %d spawned subagents per session (%d already spawned)",
			maxSubagents, count,
		), nil
	}
	return true, "", nil
}
