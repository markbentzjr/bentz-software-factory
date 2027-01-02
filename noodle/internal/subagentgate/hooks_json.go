package subagentgate

import (
	"encoding/hex"
	"encoding/json"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"

	"github.com/poteto/noodle/internal/procx"
)

func HookFileMatchesBaseAfterRemovingManaged(working, base []byte) (bool, error) {
	stripped, managed, err := stripManagedHooks(working, isManagedHook)
	if err != nil || !managed {
		return false, err
	}
	workingValue, err := decodeRawObject(stripped)
	if err != nil {
		return false, err
	}
	var baseValue map[string]any
	if err := json.Unmarshal(base, &baseValue); err != nil {
		return false, err
	}
	normalizeEmptyPreToolUse(workingValue)
	normalizeEmptyPreToolUse(baseValue)
	return reflect.DeepEqual(workingValue, baseValue), nil
}

func stripManagedHooks(data []byte, managed func(hookEntry) bool) (map[string]json.RawMessage, bool, error) {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, false, err
	}
	encoded, ok := raw["PreToolUse"]
	if !ok {
		return raw, false, nil
	}
	var groups []rawMatcherGroup
	if err := json.Unmarshal(encoded, &groups); err != nil {
		return nil, false, err
	}

	found := false
	keptGroups := make([]rawMatcherGroup, 0, len(groups))
	for _, group := range groups {
		hooks, err := decodeGroupHooks(group)
		if err != nil {
			return nil, false, err
		}
		keptHooks := make([]rawHook, 0, len(hooks))
		removedManaged := false
		for _, hook := range hooks {
			entry, exactShape, err := decodeHook(hook)
			if err != nil {
				return nil, false, err
			}
			if exactShape && managed(entry) {
				found = true
				removedManaged = true
				continue
			}
			keptHooks = append(keptHooks, hook)
		}
		// Drop groups that contained only managed hooks. Empty foreign groups,
		// unknown group fields, and foreign hooks are user content and stay.
		if len(keptHooks) > 0 || !removedManaged || hasForeignGroupFields(group) {
			if err := encodeGroupHooks(group, keptHooks); err != nil {
				return nil, false, err
			}
			keptGroups = append(keptGroups, group)
		}
	}
	if !found {
		return raw, false, nil
	}
	if len(keptGroups) == 0 {
		delete(raw, "PreToolUse")
		return raw, true, nil
	}
	encodedGroups, err := json.Marshal(keptGroups)
	if err != nil {
		return nil, false, err
	}
	raw["PreToolUse"] = encodedGroups
	return raw, found, nil
}

func decodeGroupHooks(group rawMatcherGroup) ([]rawHook, error) {
	encoded, ok := group["hooks"]
	if !ok {
		return nil, nil
	}
	var hooks []rawHook
	if err := json.Unmarshal(encoded, &hooks); err != nil {
		return nil, err
	}
	return hooks, nil
}

func encodeGroupHooks(group rawMatcherGroup, hooks []rawHook) error {
	encoded, err := json.Marshal(hooks)
	if err != nil {
		return err
	}
	group["hooks"] = encoded
	return nil
}

func encodeHook(entry hookEntry) (rawHook, error) {
	hookType, err := json.Marshal(entry.Type)
	if err != nil {
		return nil, err
	}
	command, err := json.Marshal(entry.Command)
	if err != nil {
		return nil, err
	}
	shell, err := json.Marshal(entry.Shell)
	if err != nil {
		return nil, err
	}
	failClosed, err := json.Marshal(entry.FailClosed)
	if err != nil {
		return nil, err
	}
	return rawHook{"type": hookType, "command": command, "shell": shell, "fail_closed": failClosed}, nil
}

func decodeHook(hook rawHook) (hookEntry, bool, error) {
	var entry hookEntry
	if len(hook) < 2 || len(hook) > 4 {
		return entry, false, nil
	}
	for key := range hook {
		switch key {
		case "type", "command", "shell", "fail_closed":
		default:
			return entry, false, nil
		}
	}
	rawType, ok := hook["type"]
	if !ok {
		return entry, false, nil
	}
	rawCommand, ok := hook["command"]
	if !ok {
		return entry, false, nil
	}
	if err := json.Unmarshal(rawType, &entry.Type); err != nil {
		return entry, false, err
	}
	if err := json.Unmarshal(rawCommand, &entry.Command); err != nil {
		return entry, false, err
	}
	if rawShell, ok := hook["shell"]; ok {
		if err := json.Unmarshal(rawShell, &entry.Shell); err != nil {
			return entry, false, err
		}
	}
	if rawFailClosed, ok := hook["fail_closed"]; ok {
		if err := json.Unmarshal(rawFailClosed, &entry.FailClosed); err != nil {
			return entry, false, err
		}
	}
	return entry, true, nil
}

func matcherOf(group rawMatcherGroup) string {
	var matcher string
	if encoded, ok := group["matcher"]; ok {
		_ = json.Unmarshal(encoded, &matcher)
	}
	return strings.TrimSpace(matcher)
}

func hasForeignGroupFields(group rawMatcherGroup) bool {
	for key := range group {
		if key != "matcher" && key != "hooks" {
			return true
		}
	}
	return false
}

func isManagedHook(hook hookEntry) bool {
	_, _, managed := parseManagedCommand(hook)
	return managed
}

func parseManagedCommand(hook hookEntry) (statePath string, maxSubagents int, managed bool) {
	if hook.Type != "command" {
		return "", 0, false
	}
	fields := strings.Split(hook.Command, " ")
	newShape := len(fields) == 6 &&
		fields[0] == "noodle" &&
		fields[1] == "subagent-gate" &&
		fields[2] == "--state64" &&
		fields[4] == "--max"
	if !newShape {
		return parseLegacyManagedCommand(hook.Command)
	}
	if !hook.FailClosed || hook.Shell != "bash" {
		return "", 0, false
	}
	stateBytes, err := hex.DecodeString(fields[3])
	if err != nil || len(stateBytes) == 0 {
		return "", 0, false
	}
	maxSubagents, err = strconv.Atoi(fields[5])
	if err != nil || maxSubagents < 0 {
		return "", 0, false
	}
	return string(stateBytes), maxSubagents, true
}

// parseLegacyManagedCommand recognizes hooks written by the first shipped
// gate implementation so upgrades can remove or ignore those artifacts. New
// installs always use the shell-neutral hex form above; this grammar is never
// used to build a command.
func parseLegacyManagedCommand(command string) (statePath string, maxSubagents int, managed bool) {
	rest, ok := strings.CutPrefix(command, `"`)
	if !ok {
		return "", 0, false
	}
	binEnd := closingQuotedStringEnd(rest)
	if binEnd < 0 {
		return "", 0, false
	}
	rest = rest[binEnd+1:]
	rest, ok = strings.CutPrefix(rest, ` subagent-gate --state "`)
	if !ok {
		return "", 0, false
	}
	stateEnd := closingQuotedStringEnd(rest)
	if stateEnd < 0 {
		return "", 0, false
	}
	quotedState := `"` + rest[:stateEnd] + `"`
	unquotedState, err := strconv.Unquote(quotedState)
	if err != nil {
		return "", 0, false
	}
	tail := rest[stateEnd+1:]
	maxText, ok := strings.CutPrefix(tail, " --max ")
	if !ok {
		return "", 0, false
	}
	maxSubagents, err = strconv.Atoi(maxText)
	if err != nil || maxSubagents < 0 {
		return "", 0, false
	}
	return unquotedState, maxSubagents, true
}

func closingQuotedStringEnd(value string) int {
	escaped := false
	for index, char := range value {
		if escaped {
			escaped = false
			continue
		}
		if char == '\\' {
			escaped = true
			continue
		}
		if char == '"' {
			return index
		}
	}
	return -1
}

func isManagedHookForState(hook hookEntry, statePath string) bool {
	hookStatePath, _, managed := parseManagedCommand(hook)
	return managed && hookStatePath == statePath
}

// managedHookSessionActive reports whether the process metadata for a managed
// hook points at a live session. Missing or unreadable metadata is treated as
// active: startup writes metadata after installing the hook, and preserving an
// uncertain gate fails closed without uncapping a live session.
func managedHookSessionActive(hook hookEntry) bool {
	statePath, _, managed := parseManagedCommand(hook)
	if !managed {
		return true
	}
	pid, err := procx.ReadPIDFile(filepath.Join(filepath.Dir(statePath), "process.json"))
	if err != nil {
		return true
	}
	return procx.IsPIDAlive(pid)
}

func decodeRawObject(raw map[string]json.RawMessage) (map[string]any, error) {
	decoded := make(map[string]any, len(raw))
	for key, value := range raw {
		var item any
		if err := json.Unmarshal(value, &item); err != nil {
			return nil, err
		}
		decoded[key] = item
	}
	return decoded, nil
}

func normalizeEmptyPreToolUse(value map[string]any) {
	items, ok := value["PreToolUse"].([]any)
	if ok && len(items) == 0 {
		delete(value, "PreToolUse")
	}
}
