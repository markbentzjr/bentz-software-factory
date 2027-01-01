package worktree

import (
	"errors"
	"fmt"
	"regexp"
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
	output = urlCredentialPattern.ReplaceAllString(output, `${1}***@`)
	output = quotedKeySecretPattern.ReplaceAllString(output, `${1}"***"`)
	output = quotedValueSecretPattern.ReplaceAllString(output, `${1}"***"`)
	output = escapedKeySecretPattern.ReplaceAllString(output, `${1}***${2}`)
	output = secretValuePattern.ReplaceAllString(output, `${1}${2}***`)
	return output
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
