package subagentgate

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/poteto/noodle/internal/filex"
)

// Subagent-gate hook management for Devin sessions.
//
// Devin CLI loads project-local lifecycle hooks from .devin/hooks.v1.json.
// Noodle installs one managed PreToolUse entry per session so the CLI asks the
// Noodle subagent-gate before run_subagent. The file lives inside the user's
// checkout, so install, removal, and dirty-state detection all distinguish the
// managed entry from user-owned hooks.

const (
	HookMatcher   = `^run_subagent$`
	hooksFileName = "hooks.v1.json"
)

type hookMatcherGroup struct {
	Matcher string      `json:"matcher,omitempty"`
	Hooks   []hookEntry `json:"hooks"`
}

type hookEntry struct {
	Type       string `json:"type"`
	Command    string `json:"command"`
	Shell      string `json:"shell,omitempty"`
	FailClosed bool   `json:"fail_closed,omitempty"`
}

type rawMatcherGroup map[string]json.RawMessage
type rawHook map[string]json.RawMessage

// Command builds the shell command the Devin hook invokes. It uses only
// shell-neutral tokens: the dispatcher puts Noodle's binary directory first in
// the session PATH, and the state path travels as lowercase hex so spaces,
// quotes, dollar signs, percent signs, and other shell metacharacters cannot
// be reinterpreted by whichever shell runs hooks.
func Command(statePath string, maxSubagents int) string {
	return "noodle subagent-gate --state64 " +
		hex.EncodeToString([]byte(statePath)) + " --max " + strconv.Itoa(maxSubagents)
}

// StatePath returns the counter file inside the session directory.
func StatePath(sessionDir string) string {
	return filepath.Join(sessionDir, "subagent-count.json")
}

// HookPath returns the project-local Devin hooks file.
func HookPath(projectPath string) string {
	return filepath.Join(projectPath, ".devin", hooksFileName)
}

// removeHookTempFiles deletes interrupted atomic-write siblings only when
// their contents prove they came from a managed hook update.
func removeHookTempFiles(devinDir string) error {
	entries, err := os.ReadDir(devinDir)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if entry.IsDir() || entry.Type()&os.ModeSymlink != 0 ||
			!strings.HasPrefix(entry.Name(), hooksFileName+".tmp.") {
			continue
		}
		managed, err := IsManagedHookTempFile(devinDir, entry.Name())
		if err != nil {
			return err
		}
		if !managed {
			continue
		}
		if err := os.Remove(filepath.Join(devinDir, entry.Name())); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return nil
}

func validateHooksPath(hooksPath string) error {
	dirInfo, err := os.Lstat(filepath.Dir(hooksPath))
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("inspect %s: %w", filepath.Dir(hooksPath), err)
	}
	if !dirInfo.IsDir() || dirInfo.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("%s is not a regular directory", filepath.Dir(hooksPath))
	}

	info, err := os.Lstat(hooksPath)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("inspect %s: %w", hooksPath, err)
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("%s is not a regular file", hooksPath)
	}
	return nil
}

// Install merges the managed PreToolUse hook into the project's hooks file
// without overwriting existing config: unknown top-level keys, unknown hook
// fields, and foreign hook entries are preserved.
func Install(projectPath, command, statePath string) error {
	return withHookLock(projectPath, func() error {
		return installLocked(projectPath, command, statePath)
	})
}

func installLocked(projectPath, command, statePath string) error {
	hooksPath := HookPath(projectPath)
	if err := validateHooksPath(hooksPath); err != nil {
		return err
	}
	if err := removeHookTempFiles(filepath.Dir(hooksPath)); err != nil {
		return fmt.Errorf("remove interrupted hooks write: %w", err)
	}

	var raw map[string]json.RawMessage
	data, err := os.ReadFile(hooksPath)
	switch {
	case err == nil:
		if err := json.Unmarshal(data, &raw); err != nil {
			return fmt.Errorf("parse existing %s: %w", hooksPath, err)
		}
		if raw == nil {
			raw = map[string]json.RawMessage{}
		}
	case os.IsNotExist(err):
		raw = map[string]json.RawMessage{}
	default:
		return fmt.Errorf("read %s: %w", hooksPath, err)
	}

	var groups []rawMatcherGroup
	if encoded, ok := raw["PreToolUse"]; ok {
		if err := json.Unmarshal(encoded, &groups); err != nil {
			return fmt.Errorf("parse %s PreToolUse hooks: %w", hooksPath, err)
		}
	}

	// Replace previously installed gate entries so retries stay idempotent.
	installed := false
	for _, group := range groups {
		hooks, err := decodeGroupHooks(group)
		if err != nil {
			return fmt.Errorf("parse %s PreToolUse hooks: %w", hooksPath, err)
		}
		kept := make([]rawHook, 0, len(hooks)+1)
		for _, hook := range hooks {
			entry, exactShape, err := decodeHook(hook)
			if err != nil {
				return fmt.Errorf("parse %s PreToolUse hooks: %w", hooksPath, err)
			}
			if exactShape && isManagedHook(entry) &&
				(isManagedHookForState(entry, statePath) || !managedHookSessionActive(entry)) {
				continue
			}
			kept = append(kept, hook)
		}
		if !installed && matcherOf(group) == HookMatcher {
			managed, err := encodeHook(hookEntry{Type: "command", Command: command, Shell: "bash", FailClosed: true})
			if err != nil {
				return fmt.Errorf("encode hooks: %w", err)
			}
			kept = append(kept, managed)
			installed = true
		}
		if err := encodeGroupHooks(group, kept); err != nil {
			return fmt.Errorf("encode hooks: %w", err)
		}
	}
	if !installed {
		managed, err := encodeHook(hookEntry{Type: "command", Command: command, Shell: "bash", FailClosed: true})
		if err != nil {
			return fmt.Errorf("encode hooks: %w", err)
		}
		matcher, err := json.Marshal(HookMatcher)
		if err != nil {
			return fmt.Errorf("encode hooks: %w", err)
		}
		group := rawMatcherGroup{"matcher": matcher}
		if err := encodeGroupHooks(group, []rawHook{managed}); err != nil {
			return fmt.Errorf("encode hooks: %w", err)
		}
		groups = append(groups, group)
	}

	encoded, err := json.Marshal(groups)
	if err != nil {
		return fmt.Errorf("encode hooks: %w", err)
	}
	raw["PreToolUse"] = encoded
	out, err := json.MarshalIndent(raw, "", "  ")
	if err != nil {
		return fmt.Errorf("encode %s: %w", hooksPath, err)
	}
	if err := os.MkdirAll(filepath.Dir(hooksPath), 0o755); err != nil {
		return fmt.Errorf("create %s: %w", filepath.Dir(hooksPath), err)
	}
	if err := filex.WriteFileAtomic(hooksPath, out); err != nil {
		return fmt.Errorf("write %s: %w", hooksPath, err)
	}
	return nil
}

// Remove deletes the managed hook entries for one session state file. Foreign
// hooks and config are preserved. If no foreign content remains, the hooks
// file is deleted; .devin is removed too when it becomes empty.
func Remove(projectPath, statePath string) error {
	return withHookLock(projectPath, func() error {
		return removeMatchingLocked(projectPath, func(hook hookEntry) bool {
			return isManagedHookForState(hook, statePath)
		})
	})
}

// RemoveDead deletes exact-shape managed hooks whose owning session process is
// known to be dead, while preserving live/uncertain gates, foreign hooks, and
// config. Merge uses this for crash-stale artifacts immediately before
// rebasing a completed worktree.
func RemoveDead(projectPath string) error {
	return withHookLock(projectPath, func() error {
		return removeMatchingLocked(projectPath, func(hook hookEntry) bool {
			return isManagedHook(hook) && !managedHookSessionActive(hook)
		})
	})
}

func removeMatchingLocked(projectPath string, managed func(hookEntry) bool) error {
	hooksPath := HookPath(projectPath)
	if err := validateHooksPath(hooksPath); err != nil {
		return err
	}
	if err := removeHookTempFiles(filepath.Dir(hooksPath)); err != nil {
		return fmt.Errorf("remove interrupted hooks write: %w", err)
	}
	data, err := os.ReadFile(hooksPath)
	switch {
	case os.IsNotExist(err):
		return nil
	case err != nil:
		return fmt.Errorf("read %s: %w", hooksPath, err)
	}

	raw, found, err := stripManagedHooks(data, managed)
	if err != nil {
		return fmt.Errorf("parse %s: %w", hooksPath, err)
	}
	if !found {
		return nil
	}
	if len(raw) == 0 {
		if err := os.Remove(hooksPath); err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("remove %s: %w", hooksPath, err)
		}
		// Remove only succeeds when the directory is empty; user config makes it stay.
		_ = os.Remove(filepath.Dir(hooksPath))
		return nil
	}

	out, err := json.MarshalIndent(raw, "", "  ")
	if err != nil {
		return fmt.Errorf("encode %s: %w", hooksPath, err)
	}
	if err := filex.WriteFileAtomic(hooksPath, out); err != nil {
		return fmt.Errorf("write %s: %w", hooksPath, err)
	}
	return nil
}

// FileManagedOnly reports whether data consists exclusively of managed
// subagent-gate hook entries. Unknown keys and foreign hooks make it false.
func FileManagedOnly(data []byte) (bool, error) {
	raw, managed, err := stripManagedHooks(data, isManagedHook)
	if err != nil {
		return false, err
	}
	return managed && len(raw) == 0, nil
}

// DirContainsOnlyManagedHook reports whether a .devin directory contains only
// hooks.v1.json and that file consists exclusively of managed entries.
func DirContainsOnlyManagedHook(devinDir string) (bool, error) {
	dirInfo, err := os.Lstat(devinDir)
	if err != nil {
		return false, err
	}
	if !dirInfo.IsDir() || dirInfo.Mode()&os.ModeSymlink != 0 {
		return false, nil
	}
	entries, err := os.ReadDir(devinDir)
	if err != nil {
		return false, err
	}
	hooksSeen := false
	tempSeen := false
	for _, entry := range entries {
		switch {
		case !entry.IsDir() && entry.Name() == hooksFileName:
			hooksSeen = true
		case !entry.IsDir() && strings.HasPrefix(entry.Name(), hooksFileName+".tmp."):
			managed, err := IsManagedHookTempFile(devinDir, entry.Name())
			if err != nil {
				return false, err
			}
			if !managed {
				return false, nil
			}
			tempSeen = true
		default:
			return false, nil
		}
	}
	if !hooksSeen {
		return tempSeen, nil
	}
	hooksPath := filepath.Join(devinDir, hooksFileName)
	if err := validateHooksPath(hooksPath); err != nil {
		return false, nil
	}
	data, err := os.ReadFile(hooksPath)
	if err != nil {
		return false, err
	}
	return FileManagedOnly(data)
}

// IsManagedHookTempFile recognizes an atomic-write sibling only when it is
// managed-only or differs from the current hooks file solely by managed
// entries. Prefix matches with foreign or partial content remain user data.
func IsManagedHookTempFile(devinDir, name string) (bool, error) {
	if filepath.Base(name) != name || !strings.HasPrefix(name, hooksFileName+".tmp.") {
		return false, nil
	}
	tempPath := filepath.Join(devinDir, name)
	info, err := os.Lstat(tempPath)
	if os.IsNotExist(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !info.Mode().IsRegular() {
		return false, nil
	}
	tempData, err := os.ReadFile(tempPath)
	if err != nil {
		return false, err
	}
	hooksPath := filepath.Join(devinDir, hooksFileName)
	if err := validateHooksPath(hooksPath); err != nil {
		return false, nil
	}
	hooksData, err := os.ReadFile(hooksPath)
	if os.IsNotExist(err) {
		managed, parseErr := FileManagedOnly(tempData)
		return managed, parseErr
	}
	if err != nil {
		return false, err
	}
	if managed, err := FileManagedOnly(tempData); err != nil {
		return false, nil
	} else if managed {
		return true, nil
	}
	if bytes.Equal(tempData, hooksData) {
		return false, nil
	}
	if matches, err := HookFileMatchesBaseAfterRemovingManaged(tempData, hooksData); err == nil && matches {
		return true, nil
	}
	if matches, err := HookFileMatchesBaseAfterRemovingManaged(hooksData, tempData); err == nil && matches {
		return true, nil
	}
	return false, nil
}

// HookFileMatchesBaseAfterRemovingManaged reports whether the only semantic
// difference between working and base hook files is the presence of managed
// subagent-gate entries in working. The base side is not stripped: deleting a
// managed entry that was deliberately committed is still a user-visible change.
