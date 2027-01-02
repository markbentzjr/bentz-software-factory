package loop

import (
	"strings"
)

// protectedWorktreeNames returns the worktree names that automatic pruning
// must never remove: worktrees owned by active cooks, adopted sessions,
// pending-review items, and any non-terminal order's recorded stage worktrees.
func (l *Loop) protectedWorktreeNames() map[string]bool {
	protected := map[string]bool{}
	add := func(name string) {
		if name = strings.TrimSpace(name); name != "" {
			protected[name] = true
		}
	}
	for _, cook := range l.cooks.activeCooksByOrder {
		if cook != nil {
			add(cook.worktreeName)
		}
	}
	for _, cook := range l.cooks.pendingReview {
		if cook != nil {
			add(cook.worktreeName)
		}
	}
	for orderID, order := range l.canonical.Orders {
		if order.Status.IsTerminal() {
			continue
		}
		for i, stage := range order.Stages {
			add(latestStageWorktree(stage))
			add(cookBaseName(orderID, i, stage.TaskKey))
		}
	}
	return protected
}

// pruneStaleWorktrees removes only safe old Noodle worktrees: clean worktrees
// whose branch commits have no unique work ahead of the integration branch.
// Protected worktrees (active, adopted, pending-review, or referenced by a
// non-terminal order) are always kept, as are worktrees with unmerged commits
// or uncommitted changes. Failures are logged, never fatal.
func (l *Loop) pruneStaleWorktrees() {
	if l.deps.Worktree == nil {
		return
	}
	if err := l.deps.Worktree.PruneExcept(l.protectedWorktreeNames()); err != nil {
		l.logger.Warn("automatic worktree prune failed", "err", err)
	}
}
