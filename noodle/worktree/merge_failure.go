package worktree

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// MergeFailureKind classifies merge failures for recovery automation.
type MergeFailureKind string

const (
	MergeFailureKindDirtyRoot MergeFailureKind = "dirty_root"
	MergeFailureKindConflict  MergeFailureKind = "merge_conflict"
	MergeFailureKindCommand   MergeFailureKind = "merge_command"
)

// RootDirtyError marks the merge guard that refuses to run while the primary
// checkout has uncommitted changes.
type RootDirtyError struct {
	Status string
}

func (e *RootDirtyError) Error() string {
	message := "dirty-root merge guard refused merge: root checkout has uncommitted changes — commit or stash before merging"
	if status := compactGitStatus(e.Status); status != "" {
		message += " (" + status + ")"
	}
	return message
}

func compactGitStatus(status string) string {
	status = strings.Join(strings.Fields(strings.TrimSpace(status)), " ")
	runes := []rune(status)
	if len(runes) <= 240 {
		return status
	}
	return string(runes[:240]) + "..."
}

// CommandError preserves git stdout/stderr so non-zero exits are actionable.
type CommandError struct {
	Args   []string
	Output string
	Err    error
}

func (e *CommandError) Error() string {
	if e == nil || e.Err == nil {
		return "git command failed"
	}
	if output := strings.TrimSpace(e.Output); output != "" {
		return fmt.Sprintf("%v: %s", e.Err, output)
	}
	return e.Err.Error()
}

func (e *CommandError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}

var (
	urlCredentialPattern     = regexp.MustCompile(`([A-Za-z][A-Za-z0-9+.-]*://)([^/@\s]+)@`)
	secretValuePattern       = regexp.MustCompile(`(?i)(authorization|api[-_]?key|(?:access|refresh|github)[_-]?token|client[_-]?secret|token|secret|password)(\s*[:=]\s*)[^\r\n]*`)
	quotedKeySecretPattern   = regexp.MustCompile(`(?i)("(?:authorization|api[-_]?key|(?:access|refresh|github)[_-]?token|client[_-]?secret|token|secret|password)"\s*:\s*)"[^"]*"`)
	quotedValueSecretPattern = regexp.MustCompile(`(?i)\b((?:authorization|api[-_]?key|(?:access|refresh|github)[_-]?token|client[_-]?secret|token|secret|password)\s*:\s*)"[^"]*"`)
	escapedKeySecretPattern  = regexp.MustCompile(`(?i)(\\+"(?:authorization|api[-_]?key|(?:access|refresh|github)[_-]?token|client[_-]?secret|token|secret|password)\\+"\s*:\s*\\+").*?(\\+")`)
)

func redactCommandOutput(output string) string {
	output = redactEscapedJSONObjects(output)
	output = urlCredentialPattern.ReplaceAllString(output, `${1}***@`)
	output = quotedKeySecretPattern.ReplaceAllString(output, `${1}"***"`)
	output = quotedValueSecretPattern.ReplaceAllString(output, `${1}"***"`)
	output = escapedKeySecretPattern.ReplaceAllString(output, `${1}***${2}`)
	output = secretValuePattern.ReplaceAllString(output, `${1}${2}***`)
	return output
}

// redactEscapedJSONObjects finds JSON objects embedded as escaped JSON string
// content, decodes up to four escape layers, redacts secret keys recursively,
// and then re-escapes the object at the original depth. Unlike a delimiter
// regex, JSON parsing understands escaped quotes and backslashes inside secret
// values.
func redactEscapedJSONObjects(input string) string {
	for start := 0; start < len(input); start++ {
		if input[start] != '{' || !escapedJSONObjectStart(input, start) {
			continue
		}
		end, decoded, escapeLayers, ok := decodeEscapedJSONObject(input, start)
		if !ok {
			continue
		}
		sanitized, changed := redactJSONSecretBytes([]byte(decoded))
		if !changed {
			continue
		}
		replacement := string(sanitized)
		for layer := 0; layer < escapeLayers; layer++ {
			replacement = escapeJSONStringContent(replacement)
		}
		input = input[:start] + replacement + input[end:]
		start += len(replacement) - 1
	}
	return input
}

func escapedJSONObjectStart(input string, start int) bool {
	if start+1 >= len(input) || input[start] != '{' {
		return false
	}
	idx := start + 1
	for idx < len(input) && (input[idx] == ' ' || input[idx] == '\t') {
		idx++
	}
	backslashes := 0
	for idx < len(input) && input[idx] == '\\' {
		backslashes++
		idx++
	}
	return backslashes > 0 && idx < len(input) && input[idx] == '"'
}

func decodeEscapedJSONObject(input string, start int) (int, string, int, bool) {
	const maxEscapedJSONLength = 256 * 1024
	for end := start + 1; end < len(input) && end-start <= maxEscapedJSONLength; end++ {
		if input[end] == '\n' || input[end] == '\r' {
			break
		}
		if input[end] != '}' {
			continue
		}
		raw := input[start : end+1]
		decoded, escapeLayers, ok := decodeEscapedJSONCandidate(raw)
		if !ok {
			continue
		}
		var value any
		if err := json.Unmarshal([]byte(decoded), &value); err != nil {
			continue
		}
		if _, ok := value.(map[string]any); !ok {
			continue
		}
		return end + 1, decoded, escapeLayers, true
	}
	return 0, "", 0, false
}

func decodeEscapedJSONCandidate(raw string) (string, int, bool) {
	decoded, err := strconv.Unquote(`"` + raw + `"`)
	if err != nil {
		return "", 0, false
	}
	for layers := 1; layers <= 4; layers++ {
		if json.Valid([]byte(decoded)) {
			return decoded, layers, true
		}
		next, nextErr := strconv.Unquote(`"` + decoded + `"`)
		if nextErr != nil {
			return "", 0, false
		}
		decoded = next
	}
	return "", 0, false
}

func escapeJSONStringContent(value string) string {
	encoded, err := json.Marshal(value)
	if err != nil || len(encoded) < 2 {
		return value
	}
	return string(encoded[1 : len(encoded)-1])
}

func redactJSONSecretBytes(data []byte) ([]byte, bool) {
	var value any
	if err := json.Unmarshal(data, &value); err != nil {
		return nil, false
	}
	redacted, changed := redactJSONSecretValue(value)
	if !changed {
		return nil, false
	}
	encoded, err := json.Marshal(redacted)
	if err != nil {
		return nil, false
	}
	return encoded, true
}

func redactJSONSecretValue(value any) (any, bool) {
	changed := false
	switch typed := value.(type) {
	case map[string]any:
		for key, child := range typed {
			if isJSONSecretKey(key) {
				if typed[key] != "***" {
					typed[key] = "***"
					changed = true
				}
				continue
			}
			redactedChild, childChanged := redactJSONSecretValue(child)
			if childChanged {
				typed[key] = redactedChild
				changed = true
			}
		}
		return typed, changed
	case []any:
		for i, child := range typed {
			redactedChild, childChanged := redactJSONSecretValue(child)
			if childChanged {
				typed[i] = redactedChild
				changed = true
			}
		}
		return typed, changed
	case string:
		trimmed := strings.TrimSpace(typed)
		if len(trimmed) < 2 || (trimmed[0] != '{' && trimmed[0] != '[') || !json.Valid([]byte(trimmed)) {
			return typed, false
		}
		var nested any
		if err := json.Unmarshal([]byte(trimmed), &nested); err != nil {
			return typed, false
		}
		redactedNested, nestedChanged := redactJSONSecretValue(nested)
		if !nestedChanged {
			return typed, false
		}
		encoded, err := json.Marshal(redactedNested)
		if err != nil {
			return typed, false
		}
		return string(encoded), true
	default:
		return typed, false
	}
}

func isJSONSecretKey(key string) bool {
	normalized := strings.ToLower(strings.TrimSpace(key))
	normalized = strings.NewReplacer("_", "", "-", "", " ", "").Replace(normalized)
	switch normalized {
	case "authorization", "apikey", "accesstoken", "refreshtoken", "githubtoken", "clientsecret", "token", "secret", "password":
		return true
	default:
		return false
	}
}

func redactCommandArgs(args []string) []string {
	redacted := append([]string(nil), args...)
	for i := range redacted {
		redacted[i] = redactCommandOutput(redacted[i])
	}
	return redacted
}

// MergeFailureError carries the exact branch and checkout state needed to
// recover unmerged cook work after a merge failure.
type MergeFailureError struct {
	Kind         MergeFailureKind
	Mode         string
	Branch       string
	WorktreeName string
	WorktreePath string
	Head         string
	WorktreeHead string
	Err          error
}

func (e *MergeFailureError) Error() string {
	if e == nil || e.Err == nil {
		return "merge failed"
	}
	return e.Err.Error()
}

func (e *MergeFailureError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}

func classifyMergeFailure(err error) MergeFailureKind {
	var rootErr *RootDirtyError
	if errors.As(err, &rootErr) {
		return MergeFailureKindDirtyRoot
	}
	var conflictErr *MergeConflictError
	if errors.As(err, &conflictErr) {
		return MergeFailureKindConflict
	}
	return MergeFailureKindCommand
}

// WorktreeState is a point-in-time inspection of a cook worktree and branch.
type WorktreeState struct {
	Name         string
	Branch       string
	Path         string
	Head         string
	WorktreeHead string
	Dirty        bool
	Exists       bool
}

// Inspect returns recovery state for a named worktree without mutating it.
func (a *App) Inspect(name string) (WorktreeState, error) {
	path := a.resolveWorktreePath(name)
	state := WorktreeState{
		Name:   name,
		Branch: a.resolveBranchName(name),
		Path:   path,
		Exists: IsRealWorktree(path),
	}
	if state.Branch != "" {
		state.Head, _ = a.gitOutput("rev-parse", state.Branch)
	}
	if state.Exists {
		state.WorktreeHead, _ = a.gitOutput("-C", path, "rev-parse", "HEAD")
		status, err := a.gitOutput("-C", path, "status", "--porcelain")
		if err != nil {
			state.Dirty = true
		} else {
			state.Dirty = strings.TrimSpace(status) != ""
		}
	}
	return state, nil
}

func (a *App) mergeFailure(name, mode, branch, wtPath string, err error) error {
	var existing *MergeFailureError
	if errors.As(err, &existing) {
		return err
	}
	headRef := branch
	if mode == "remote" {
		headRef = "origin/" + branch
	}
	head, _ := a.gitOutput("rev-parse", headRef)
	worktreeHead := ""
	if wtPath != "" && IsRealWorktree(wtPath) {
		worktreeHead, _ = a.gitOutput("-C", wtPath, "rev-parse", "HEAD")
	}
	return &MergeFailureError{
		Kind:         classifyMergeFailure(err),
		Mode:         mode,
		Branch:       branch,
		WorktreeName: name,
		WorktreePath: wtPath,
		Head:         strings.TrimSpace(head),
		WorktreeHead: strings.TrimSpace(worktreeHead),
		Err:          err,
	}
}
