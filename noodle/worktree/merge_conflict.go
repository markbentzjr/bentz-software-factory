package worktree

import "fmt"

// MergeConflictError marks deterministic git merge/rebase conflicts so callers
// can avoid retry loops and surface manual resolution paths.
type MergeConflictError struct {
	Branch string
	Err    error
}

func (e *MergeConflictError) Error() string {
	branch := e.Branch
	if branch == "" {
		branch = "unknown"
	}
	message := fmt.Sprintf("merge conflict on branch %s", branch)
	if e.Err != nil {
		message += ": " + e.Err.Error()
	}
	return message
}

func (e *MergeConflictError) Unwrap() error {
	return e.Err
}
