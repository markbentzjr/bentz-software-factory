package worktree

import (
	"fmt"
	"os"
	"strings"
)

// MergeOpts holds optional parameters for Merge.
type MergeOpts struct {
	// Into overrides the integration branch for this merge.
	Into string
}

// MergeRemoteOpts holds optional parameters for MergeRemoteBranch.
type MergeRemoteOpts struct {
	// ExpectedHead is the exact remote head commit that may be merged. When
	// set, the freshly fetched remote-tracking ref must match it before merge.
	ExpectedHead string
}

// MergeReport describes non-fatal recovery state left behind by a merge.
type MergeReport struct {
	Warnings []string
}

// Merge rebases the worktree branch onto a target branch, merges, and cleans up.
func (a *App) Merge(name string, opts ...MergeOpts) error {
	_, err := a.MergeWithWarnings(name, opts...)
	return err
}

// MergeWithWarnings is Merge plus structured cleanup warnings for programmatic
// callers that run with Quiet output suppressed.
func (a *App) MergeWithWarnings(name string, opts ...MergeOpts) (MergeReport, error) {
	report := MergeReport{}
	var o MergeOpts
	if len(opts) > 0 {
		o = opts[0]
	}
	base := a.integrationBranch()
	if o.Into != "" {
		base = o.Into
	}
	wtPath := WorktreePath(a.Root, name)
	mergeBranch := a.resolveBranchName(name)
	if err := a.acquireMergeLock(); err != nil {
		return report, err
	}
	defer a.releaseMergeLock()

	if _, err := os.Stat(wtPath); os.IsNotExist(err) {
		return report, fmt.Errorf("worktree '%s' does not exist at %s", name, wtPath)
	}
	if err := a.assertCWDSafe(name); err != nil {
		return report, err
	}

	branch, _ := a.gitOutput("branch", "--show-current")
	if branch != base {
		return report, fmt.Errorf("not on %s branch (on '%s'). Run: git checkout %s", base, branch, base)
	}

	if err := a.assertRootClean(); err != nil {
		return report, a.mergeFailure(name, "local", mergeBranch, wtPath, err)
	}

	commits := a.countUnmergedCommits(name)
	if commits == 0 {
		a.info(fmt.Sprintf("No commits on '%s' — nothing to merge", name))
		a.info(fmt.Sprintf("Use '%s cleanup %s' to remove without merging", a.cmdName(), name))
		return report, nil
	}
	a.info(fmt.Sprintf("%d commit(s) to merge", commits))

	stashed := false
	status, statusErr := a.gitOutput("-C", wtPath, "status", "--porcelain", "--untracked-files=all")
	if statusErr != nil {
		return report, a.mergeFailure(name, "local", mergeBranch, wtPath, fmt.Errorf("inspect worktree before rebase: %w", statusErr))
	}
	if strings.TrimSpace(status) != "" {
		a.info("Stashing worktree changes before rebase...")
		if err := a.gitRunWithDetails("-C", wtPath, "stash", "--include-untracked", "--quiet"); err != nil {
			return report, a.mergeFailure(name, "local", mergeBranch, wtPath, fmt.Errorf("stash worktree changes before rebase: %w", err))
		}
		stashed = true
	}

	a.info(fmt.Sprintf("Rebasing %s onto %s...", name, base))
	if err := a.gitRunWithDetails("-C", wtPath, "rebase", base); err != nil {
		rebaseHadConflicts := a.hasMergeConflicts(wtPath)
		if stashed {
			_ = a.git("-C", wtPath, "rebase", "--abort").Run()
			if restoreErr := a.gitRunWithDetails("-C", wtPath, "stash", "pop", "--quiet"); restoreErr != nil {
				err = fmt.Errorf("rebase failed and restoring stashed worktree changes also failed: %w", restoreErr)
			}
		}
		if rebaseHadConflicts {
			return report, a.mergeFailure(name, "local", mergeBranch, wtPath, &MergeConflictError{Branch: mergeBranch, Err: err})
		}
		return report, a.mergeFailure(name, "local", mergeBranch, wtPath, fmt.Errorf("rebase failed — resolve conflicts manually in %s: %w", wtPath, err))
	}

	if stashed {
		if err := a.gitRunWithDetails("-C", wtPath, "stash", "pop", "--quiet"); err != nil {
			return report, a.mergeFailure(name, "local", mergeBranch, wtPath, fmt.Errorf("restore stashed worktree changes after rebase: %w", err))
		}
	}

	a.info(fmt.Sprintf("Merging %s into %s...", mergeBranch, base))
	if err := a.gitRunWithDetails("merge", mergeBranch); err != nil {
		if a.hasMergeConflicts(a.Root) {
			return report, a.mergeFailure(name, "local", mergeBranch, wtPath, &MergeConflictError{Branch: mergeBranch, Err: err})
		}
		return report, a.mergeFailure(name, "local", mergeBranch, wtPath, fmt.Errorf("merge failed: %w", err))
	}

	warnings := a.cleanupWorktreeAndBranch(wtPath, mergeBranch, false)
	report.Warnings = append([]string(nil), warnings...)

	a.installDeps(a.Root)
	for _, warning := range warnings {
		a.warnf("WARNING: %s\n", warning)
	}

	a.printf("\nDone. %s merged into %s and cleaned up.\n", name, base)
	return report, nil
}

func (a *App) MergeRemoteBranch(branch string, opts ...MergeRemoteOpts) error {
	branch = strings.TrimSpace(branch)
	if branch == "" {
		return fmt.Errorf("remote branch not set")
	}

	base := a.integrationBranch()
	if err := a.acquireMergeLock(); err != nil {
		return err
	}
	defer a.releaseMergeLock()

	current, _ := a.gitOutput("branch", "--show-current")
	if current != base {
		return fmt.Errorf("not on %s branch (on '%s'). Run: git checkout %s", base, current, base)
	}
	if err := a.assertRootClean(); err != nil {
		return a.mergeFailure("", "remote", branch, "", err)
	}

	a.info(fmt.Sprintf("Fetching remote branch %s...", branch))
	fetchRefspec := "+refs/heads/" + branch + ":refs/remotes/origin/" + branch
	if err := a.gitRunWithDetails("fetch", "origin", fetchRefspec); err != nil {
		return a.mergeFailure("", "remote", branch, "", fmt.Errorf("fetch remote branch %s: %w", branch, err))
	}

	expectedHead := ""
	if len(opts) > 0 {
		expectedHead = strings.TrimSpace(opts[0].ExpectedHead)
	}
	if expectedHead != "" {
		actualHead, err := a.gitOutput("rev-parse", "--verify", "refs/remotes/origin/"+branch)
		if err != nil {
			return a.mergeFailure("", "remote", branch, "", fmt.Errorf("verify remote branch %s head: %w", branch, err))
		}
		if !strings.EqualFold(strings.TrimSpace(actualHead), expectedHead) {
			return a.mergeFailure("", "remote", branch, "", fmt.Errorf("remote branch %s head mismatch: expected %s, got %s", branch, expectedHead, strings.TrimSpace(actualHead)))
		}
	}

	mergeRef := "origin/" + branch
	a.info(fmt.Sprintf("Merging %s into %s...", mergeRef, base))
	if err := a.gitRunWithDetails("merge", mergeRef); err != nil {
		if a.hasMergeConflicts(a.Root) {
			return a.mergeFailure("", "remote", branch, "", &MergeConflictError{Branch: mergeRef, Err: err})
		}
		return a.mergeFailure("", "remote", branch, "", fmt.Errorf("merge remote branch %s: %w", branch, err))
	}

	a.cleanRemote(branch)

	a.installDeps(a.Root)
	a.printf("\nDone. %s merged into %s.\n", mergeRef, base)
	return nil
}
