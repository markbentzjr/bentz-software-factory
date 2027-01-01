package loop

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	"github.com/poteto/noodle/worktree"
)

func (l *Loop) buildWorktreePreservation(cook *cookHandle, failureKind string, mergeErr error) *worktreePreservation {
	if cook == nil {
		return nil
	}
	mode, remoteBranch, remoteHead := l.resolveMergeMode(cook)
	if mode != "remote" || remoteBranch == "" {
		if _, hasTerminalSync, err := l.readSessionSyncResult(cookSessionID(cook)); err == nil && !hasTerminalSync {
			if delivery, hasDelivery, err := l.readSessionDeliveryResult(cookSessionID(cook)); err == nil && hasDelivery {
				mode = "remote"
				remoteBranch = strings.TrimSpace(delivery.Branch)
				remoteHead = ""
			}
		}
	}
	worktreeName := strings.TrimSpace(cook.worktreeName)
	worktreePath := strings.TrimSpace(cook.worktreePath)
	if worktreePath == "" && worktreeName != "" {
		worktreePath = l.worktreePath(worktreeName)
	}
	record := &worktreePreservation{
		OrderID:      cook.orderID,
		StageIndex:   cook.stageIndex,
		SessionID:    cookSessionID(cook),
		WorktreeName: worktreeName,
		WorktreePath: worktreePath,
		Mode:         mode,
		FailureKind:  strings.TrimSpace(failureKind),
		PreservedAt:  timeNowUTC(l.deps.Now),
	}
	if remoteBranch != "" {
		record.RemoteBranch = remoteBranch
		record.RemoteHead = remoteHead
		if record.RemoteHead == "" {
			record.RemoteHead = l.remoteBranchHead(remoteBranch)
		}
	}

	if worktreeName != "" && l.deps.Worktree != nil {
		if state, err := l.deps.Worktree.Inspect(worktreeName); err == nil {
			if state.Branch != "" {
				record.Branch = state.Branch
			}
			if state.Path != "" {
				record.WorktreePath = state.Path
			}
			record.Head = strings.TrimSpace(state.Head)
			record.WorktreeHead = strings.TrimSpace(state.WorktreeHead)
			record.Dirty = state.Dirty
		}
	}

	var failure *worktree.MergeFailureError
	if errors.As(mergeErr, &failure) {
		if failure.Kind != "" {
			record.FailureKind = string(failure.Kind)
		}
		if failure.Mode != "" {
			record.Mode = failure.Mode
		}
		if failure.Branch != "" {
			if failure.Mode == "remote" {
				record.RemoteBranch = failure.Branch
				if record.Branch == "" {
					record.Branch = failure.Branch
				}
			} else {
				record.Branch = failure.Branch
			}
		}
		if failure.WorktreeName != "" {
			record.WorktreeName = failure.WorktreeName
		}
		if failure.WorktreePath != "" {
			record.WorktreePath = failure.WorktreePath
		}
		if failure.Head != "" {
			if failure.Mode == "remote" {
				if record.RemoteHead == "" {
					record.RemoteHead = failure.Head
				}
			} else {
				record.Head = failure.Head
			}
		}
		if failure.WorktreeHead != "" {
			record.WorktreeHead = failure.WorktreeHead
		}
	}

	if record.Branch == "" {
		record.Branch = record.RemoteBranch
	}
	if record.Branch == "" {
		record.Branch = worktreeName
	}
	if record.Head == "" {
		record.Head = record.WorktreeHead
	}
	if record.Head == "" && record.Mode == "remote" {
		record.Head = record.RemoteHead
	}
	if record.Branch == "" && record.WorktreePath == "" && record.Head == "" {
		return nil
	}
	return record
}

type cancellationPreservationError struct {
	err error
}

func (e *cancellationPreservationError) Error() string {
	return e.err.Error()
}

func (e *cancellationPreservationError) Unwrap() error {
	return e.err
}

// persistCancellationBaseline writes the branch/head/path recovery metadata
// before cancellation irreversibly stops the session. The post-stop finalizer
// refreshes this record with a dirty-work checkpoint.
func (l *Loop) persistCancellationBaseline(cook *cookHandle) error {
	record := l.buildWorktreePreservation(cook, failureKindCancellation, nil)
	if record == nil {
		return nil
	}
	cook.failureKind = failureKindCancellation
	cook.preservation = record
	if err := l.persistWorktreePreservationMetadata(cook); err != nil {
		return &cancellationPreservationError{err: fmt.Errorf("persist cancellation recovery baseline: %w", err)}
	}
	return nil
}

func (l *Loop) finalizeCancellationPreservation(cook *cookHandle) error {
	if _, err := l.prepareCancellationPreservation(cook); err != nil {
		return &cancellationPreservationError{err: err}
	}
	if err := l.persistWorktreePreservationMetadata(cook); err != nil {
		return &cancellationPreservationError{err: fmt.Errorf("persist cancellation recovery metadata: %w", err)}
	}
	return nil
}

func (l *Loop) prepareCancellationPreservation(cook *cookHandle) (*worktreePreservation, error) {
	record := l.buildWorktreePreservation(cook, failureKindCancellation, nil)
	if record == nil {
		return nil, nil
	}
	cook.failureKind = failureKindCancellation
	cook.preservation = record
	if record.Dirty {
		checkpointPath, err := l.writeCancellationCheckpoint(record)
		if err != nil {
			return record, fmt.Errorf("preserve dirty cook worktree checkpoint: %w", err)
		}
		record.CheckpointPath = checkpointPath
	}
	return record, nil
}

func (l *Loop) persistWorktreePreservationMetadata(cook *cookHandle) error {
	if cook == nil || cook.preservation == nil {
		return nil
	}
	if err := l.ensureCanonicalOrderFromOrders(cook.orderID); err != nil {
		return fmt.Errorf("load canonical order for worktree preservation: %w", err)
	}
	node, ok := l.canonical.Orders[cook.orderID]
	if !ok || cook.stageIndex < 0 || cook.stageIndex >= len(node.Stages) {
		return fmt.Errorf("canonical stage %d for order %q is missing during worktree preservation", cook.stageIndex, cook.orderID)
	}
	stage := node.Stages[cook.stageIndex]
	if stage.Extra == nil {
		stage.Extra = make(map[string]json.RawMessage)
	}
	writeRawJSONValue(stage.Extra, worktreePreservationExtraKey, cook.preservation)
	node.Stages[cook.stageIndex] = stage
	node.UpdatedAt = timeNowUTC(l.deps.Now)
	l.canonical.Orders[cook.orderID] = node
	if err := l.persistCanonicalCheckpoint(); err != nil {
		return fmt.Errorf("persist worktree preservation checkpoint: %w", err)
	}
	if err := l.writeProjectionState(); err != nil {
		return fmt.Errorf("persist worktree preservation projection: %w", err)
	}
	if err := l.loadOrdersState(); err != nil {
		return fmt.Errorf("reload orders after worktree preservation: %w", err)
	}
	return nil
}

func (l *Loop) remoteBranchHead(branch string) string {
	branch = strings.TrimSpace(branch)
	if branch == "" {
		return ""
	}

	if _, err := runGitForCheckpoint(l.projectDir, "remote", "get-url", "origin"); err == nil {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, "git", "-C", l.projectDir, "ls-remote", "origin", "refs/heads/"+branch)
		cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
		if out, err := cmd.Output(); err == nil {
			for _, line := range strings.Split(string(out), "\n") {
				fields := strings.Fields(line)
				if len(fields) == 2 && fields[1] == "refs/heads/"+branch {
					return strings.TrimSpace(fields[0])
				}
			}
			return ""
		}
	}
	if head, err := runGitForCheckpoint(l.projectDir, "rev-parse", "--verify", "refs/remotes/origin/"+branch); err == nil {
		return strings.TrimSpace(string(head))
	}
	return ""
}

func (l *Loop) writeCancellationCheckpoint(record *worktreePreservation) (string, error) {
	if record == nil || strings.TrimSpace(record.WorktreePath) == "" || !worktree.IsRealWorktree(record.WorktreePath) {
		return "", nil
	}
	base := filepath.Join(l.runtimeDir, "recoveries", sanitizeRecoveryName(record.OrderID)+fmt.Sprintf("-stage-%d-", record.StageIndex)+timeNowUTC(l.deps.Now).Format("20060102-150405"))
	checkpointDir := base
	for i := 1; ; i++ {
		if _, err := os.Stat(checkpointDir); os.IsNotExist(err) {
			break
		}
		checkpointDir = fmt.Sprintf("%s-%d", base, i)
	}
	if err := os.MkdirAll(checkpointDir, 0o755); err != nil {
		return "", err
	}

	diff, err := runGitForCheckpoint(record.WorktreePath, "diff", "--binary", "--no-ext-diff", "HEAD", "--")
	if err != nil {
		return "", fmt.Errorf("capture checkpoint diff: %w", err)
	}
	if err := os.WriteFile(filepath.Join(checkpointDir, "checkpoint.patch"), diff, 0o644); err != nil {
		return "", fmt.Errorf("write checkpoint patch: %w", err)
	}

	untracked, err := runGitForCheckpoint(record.WorktreePath, "ls-files", "--others", "--exclude-standard", "-z")
	if err != nil {
		return "", fmt.Errorf("list checkpoint untracked files: %w", err)
	}
	copied := 0
	for _, name := range splitNulStrings(string(untracked)) {
		ok, err := copyUntrackedCheckpointFile(record.WorktreePath, checkpointDir, name)
		if err != nil {
			return "", err
		}
		if ok {
			copied++
		}
	}
	record.UntrackedFiles = copied

	manifest := *record
	manifest.CheckpointPath = checkpointDir
	data, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return "", fmt.Errorf("encode checkpoint manifest: %w", err)
	}
	if err := os.WriteFile(filepath.Join(checkpointDir, "recovery.json"), append(data, '\n'), 0o644); err != nil {
		return "", fmt.Errorf("write checkpoint manifest: %w", err)
	}
	return checkpointDir, nil
}

func runGitForCheckpoint(dir string, args ...string) ([]byte, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok {
			return nil, fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(string(exitErr.Stderr)))
		}
		return nil, fmt.Errorf("git %s: %w", strings.Join(args, " "), err)
	}
	return out, nil
}

func splitNulStrings(value string) []string {
	parts := strings.Split(value, "\x00")
	out := parts[:0]
	for _, part := range parts {
		if part != "" {
			out = append(out, part)
		}
	}
	return out
}

func copyUntrackedCheckpointFile(worktreePath, checkpointDir, name string) (bool, error) {
	rel := filepath.Clean(filepath.FromSlash(name))
	if rel == "." || filepath.IsAbs(rel) || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return false, fmt.Errorf("checkpoint untracked path escapes worktree: %q", name)
	}
	src := filepath.Join(worktreePath, rel)
	info, err := os.Lstat(src)
	if err != nil {
		return false, fmt.Errorf("stat checkpoint untracked file %q: %w", name, err)
	}
	if !info.Mode().IsRegular() {
		return false, nil
	}
	data, err := os.ReadFile(src)
	if err != nil {
		return false, fmt.Errorf("read checkpoint untracked file %q: %w", name, err)
	}
	dst := filepath.Join(checkpointDir, "untracked", rel)
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return false, fmt.Errorf("create checkpoint untracked directory for %q: %w", name, err)
	}
	if err := os.WriteFile(dst, data, info.Mode().Perm()); err != nil {
		return false, fmt.Errorf("write checkpoint untracked file %q: %w", name, err)
	}
	return true, nil
}

func sanitizeRecoveryName(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return "order"
	}
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' || r == '_' || r == '.' {
			return r
		}
		return '-'
	}, value)
}

func hasWorktreePreservationMetadata(extra map[string]json.RawMessage) bool {
	if len(extra) == 0 {
		return false
	}
	raw, ok := extra[worktreePreservationExtraKey]
	if !ok || len(raw) == 0 {
		return false
	}
	var record worktreePreservation
	return json.Unmarshal(raw, &record) == nil && (record.Branch != "" || record.RemoteBranch != "" || record.WorktreePath != "" || record.Head != "" || record.RemoteHead != "")
}

func preservedWorktreeResumeContext(extra map[string]json.RawMessage) string {
	if !hasWorktreePreservationMetadata(extra) {
		return ""
	}
	var record worktreePreservation
	if err := json.Unmarshal(extra[worktreePreservationExtraKey], &record); err != nil {
		return ""
	}
	parts := []string{}
	if record.Branch != "" {
		parts = append(parts, "branch "+record.Branch)
	}
	if record.RemoteBranch != "" {
		parts = append(parts, "remote branch "+record.RemoteBranch)
	}
	if record.WorktreePath != "" {
		parts = append(parts, "worktree "+record.WorktreePath)
	}
	if record.Head != "" {
		parts = append(parts, "head "+record.Head)
	}
	if record.RemoteHead != "" {
		parts = append(parts, "remote head "+record.RemoteHead)
	}
	if record.Dirty {
		parts = append(parts, "the checkout contains preserved uncommitted work")
	}
	if record.CheckpointPath != "" {
		parts = append(parts, "checkpoint "+record.CheckpointPath)
	}
	return "Preserved recovery state from the previous " + record.FailureKind + " (" + strings.Join(parts, ", ") + "). Reuse the existing branch/worktree contents instead of restarting implementation; do not reset, clean, or overwrite preserved work."
}

func mergeFailureKind(err error) string {
	var failure *worktree.MergeFailureError
	if errors.As(err, &failure) && failure.Kind != "" {
		return string(failure.Kind)
	}
	var rootErr *worktree.RootDirtyError
	if errors.As(err, &rootErr) {
		return string(worktree.MergeFailureKindDirtyRoot)
	}
	var conflictErr *worktree.MergeConflictError
	if errors.As(err, &conflictErr) {
		return string(worktree.MergeFailureKindConflict)
	}
	return string(worktree.MergeFailureKindCommand)
}

func mergeFailureReasonPrefix(kind string) string {
	switch kind {
	case string(worktree.MergeFailureKindDirtyRoot):
		return "merge refused by dirty-root guard"
	case string(worktree.MergeFailureKindConflict):
		return "merge conflict"
	default:
		return "merge command failed"
	}
}

func applyPreservationMergeIdentity(cook *cookHandle) {
	if cook == nil || cook.preservation == nil {
		return
	}
	if cook.preservation.Mode == "remote" {
		cook.mergeMode = "remote"
	}
	if branch := strings.TrimSpace(cook.preservation.RemoteBranch); branch != "" {
		cook.mergeBranch = branch
	}
	if head := strings.TrimSpace(cook.preservation.RemoteHead); head != "" {
		cook.mergeHead = head
	}
}

func worktreePreservationSummary(record *worktreePreservation) string {
	if record == nil {
		return ""
	}
	parts := []string{}
	if record.SessionID != "" {
		parts = append(parts, "session "+record.SessionID)
	}
	if record.Branch != "" {
		parts = append(parts, "branch "+record.Branch)
	}
	if record.RemoteBranch != "" {
		parts = append(parts, "remote branch "+record.RemoteBranch)
	}
	if record.WorktreePath != "" {
		parts = append(parts, "worktree "+record.WorktreePath)
	}
	if record.Head != "" {
		parts = append(parts, "head "+record.Head)
	}
	if record.RemoteHead != "" {
		parts = append(parts, "remote head "+record.RemoteHead)
	}
	parts = append(parts, fmt.Sprintf("order %s stage %d", record.OrderID, record.StageIndex))
	if record.CheckpointPath != "" {
		parts = append(parts, "checkpoint "+record.CheckpointPath)
	}
	return "preserved unmerged cook work (" + strings.Join(parts, ", ") + "); reuse the preserved branch/worktree for recovery"
}
