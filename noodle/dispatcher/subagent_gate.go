package dispatcher

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Subagent-gate enforcement for Devin sessions.
//
// Devin CLI loads project-local lifecycle hooks from `.devin/hooks.v1.json`
// (PreToolUse command hooks; exit code 2 blocks the tool call). Dispatch
// installs a managed hook entry that runs `noodle subagent-gate`, which counts
// spawns atomically in the Noodle session directory and denies the call once
// the profile's max_subagents budget is spent.

const (
	subagentGateHookMarker   = "subagent-gate"
	subagentGateMatcher      = `^run_subagent$`
	subagentCountFilename    = "subagent-count.json"
	subagentCountLockSuffix  = ".lock"
	subagentGateLockWait     = 50 * time.Millisecond
	subagentGateLockDeadline = 10 * time.Second
)

// devinHooksFile mirrors the `.devin/hooks.v1.json` schema: lifecycle event
// names map to matcher groups, each holding a list of hook entries.
type devinHooksFile struct {
	PreToolUse []devinHookMatcher `json:"PreToolUse,omitempty"`
}

type devinHookMatcher struct {
	Matcher string           `json:"matcher,omitempty"`
	Hooks   []devinHookEntry `json:"hooks"`
}

type devinHookEntry struct {
	Type    string `json:"type"`
	Command string `json:"command"`
}

// SubagentGateCommand builds the shell command the Devin hook invokes.
func SubagentGateCommand(noodleBin, statePath string, maxSubagents int) string {
	bin := strings.TrimSpace(noodleBin)
	if bin == "" {
		bin = "noodle"
	}
	return strconv.Quote(bin) + " subagent-gate --state " +
		strconv.Quote(statePath) + " --max " + strconv.Itoa(maxSubagents)
}

// SubagentGateStatePath returns the counter file inside the session directory.
func SubagentGateStatePath(sessionDir string) string {
	return filepath.Join(sessionDir, subagentCountFilename)
}

// InstallSubagentGateHook merges the managed PreToolUse hook into
// worktreePath/.devin/hooks.v1.json without overwriting existing config:
// unknown top-level keys and foreign hook entries are preserved.
func InstallSubagentGateHook(worktreePath, command string) error {
	devinDir := filepath.Join(worktreePath, ".devin")
	hooksPath := filepath.Join(devinDir, "hooks.v1.json")

	var raw map[string]json.RawMessage
	data, err := os.ReadFile(hooksPath)
	switch {
	case err == nil:
		if err := json.Unmarshal(data, &raw); err != nil {
			return fmt.Errorf("parse existing %s: %w", hooksPath, err)
		}
	case os.IsNotExist(err):
		raw = map[string]json.RawMessage{}
	default:
		return fmt.Errorf("read %s: %w", hooksPath, err)
	}

	var hooks devinHooksFile
	if encoded, ok := raw["PreToolUse"]; ok {
		if err := json.Unmarshal(encoded, &hooks.PreToolUse); err != nil {
			return fmt.Errorf("parse %s PreToolUse hooks: %w", hooksPath, err)
		}
	}

	// Replace any previously installed gate entry so retries stay idempotent.
	entry := devinHookEntry{Type: "command", Command: command}
	installed := false
	for i := range hooks.PreToolUse {
		group := &hooks.PreToolUse[i]
		kept := group.Hooks[:0]
		for _, hook := range group.Hooks {
			if strings.Contains(hook.Command, subagentGateHookMarker) {
				continue
			}
			kept = append(kept, hook)
		}
		group.Hooks = kept
		if !installed && strings.TrimSpace(group.Matcher) == subagentGateMatcher {
			group.Hooks = append(group.Hooks, entry)
			installed = true
		}
	}
	if !installed {
		hooks.PreToolUse = append(hooks.PreToolUse, devinHookMatcher{
			Matcher: subagentGateMatcher,
			Hooks:   []devinHookEntry{entry},
		})
	}

	encoded, err := json.Marshal(hooks.PreToolUse)
	if err != nil {
		return fmt.Errorf("encode hooks: %w", err)
	}
	raw["PreToolUse"] = encoded
	out, err := json.MarshalIndent(raw, "", "  ")
	if err != nil {
		return fmt.Errorf("encode %s: %w", hooksPath, err)
	}
	if err := os.MkdirAll(devinDir, 0o755); err != nil {
		return fmt.Errorf("create %s: %w", devinDir, err)
	}
	if err := os.WriteFile(hooksPath, out, 0o644); err != nil {
		return fmt.Errorf("write %s: %w", hooksPath, err)
	}
	return nil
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
	if err := os.WriteFile(statePath, payload, 0o644); err != nil {
		return false, count, fmt.Errorf("write subagent counter: %w", err)
	}
	return true, count, nil
}

// acquireGateLock takes a cross-platform advisory lock using atomic
// create-or-fail, retrying until the deadline.
func acquireGateLock(lockPath string) (func(), error) {
	deadline := time.Now().Add(subagentGateLockDeadline)
	for {
		file, err := os.OpenFile(lockPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
		if err == nil {
			_ = file.Close()
			return func() { _ = os.Remove(lockPath) }, nil
		}
		if !os.IsExist(err) {
			return nil, fmt.Errorf("acquire subagent counter lock: %w", err)
		}
		// A crashed holder can leave the lock behind; reclaim stale locks.
		if info, statErr := os.Stat(lockPath); statErr == nil &&
			time.Since(info.ModTime()) > subagentGateLockDeadline {
			_ = os.Remove(lockPath)
			continue
		}
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("acquire subagent counter lock: timed out")
		}
		time.Sleep(subagentGateLockWait)
	}
}

// RunSubagentGate is the hook entrypoint invoked as
// `noodle subagent-gate --state <file> --max <n>`. It consumes the PreToolUse
// payload on stdin and returns whether the spawn may proceed along with the
// message to show the agent when it may not.
func RunSubagentGate(stdin io.Reader, statePath string, maxSubagents int) (allowed bool, reason string, err error) {
	// The hook payload is informational for the gate; drain it so callers that
	// stream stdin do not deadlock.
	_, _ = io.Copy(io.Discard, stdin)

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
