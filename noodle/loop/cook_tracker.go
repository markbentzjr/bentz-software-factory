package loop

// cookTracker groups the fields that track active, adopted, and pending-review cooks.
type cookTracker struct {
	activeCooksByOrder map[string]*cookHandle
	adoptedTargets     map[string]string
	adoptedSessions    []string
	pendingReview      map[string]*pendingReviewCook
	// blockedMerges holds completed cooks whose merge was refused because the
	// root checkout is dirty. Their worktrees and branches are retained and
	// drainMergeResults retries the merge each cycle.
	blockedMerges []*cookHandle
}
