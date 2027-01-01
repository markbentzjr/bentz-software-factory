# Worktree Prune Uses Patch Equivalence

- `noodle worktree prune` auto-cleans only worktrees that are safe by content, not just by commit ancestry.
- Safety rule is based on `git cherry <base> <branch>`:
  - no `+` lines means every branch commit is already represented on the integration branch (`main` by default, or configured integration branch),
  - `-` lines are patch-equivalent commits already landed with different hashes (for example via cherry-pick or rebase).
- Prune also requires a clean worktree (`git status --porcelain` empty). Patch-equivalent but dirty worktrees are skipped.
- Stale directories in `.worktrees/` without git metadata are removed as filesystem cleanup.
- `PruneExcept(protected)` is the automated variant the scheduler loop calls (after reconcile and after merges). It only touches worktrees under `.worktrees/` (other sources are skipped entirely) and always skips the protected name set the loop builds from active cooks, adopted targets, pending review, and non-terminal order stage worktrees.
- Worktree cleanup force-removes on `git worktree remove` failure, so a concurrent `prune`/`cleanup` run in the real workspace can delete a worktree holding uncommitted agent work. Commit early; never treat an uncommitted worktree as durable.
- `worktree.App.assertRootClean` checks `git status --porcelain` (staged, unstaged, and untracked) and returns the typed `*worktree.RootDirtyError`. It excludes `.worktrees/`, `.noodle/`, and an untracked `.gitignore` that only holds the managed `.worktrees/` entry, all of which Noodle itself creates. When the loop sees `RootDirtyError` it parks the cook in `cooks.blockedMerges`, keeps the stage in persisted `merging` status, never cleans the worktree/branch, and `drainMergeResults` retries the merge each cycle until the root is clean.

See also [[codebase/worktree-gotchas]], [[codebase/worktree-skill-entrypoint]], [[principles/make-operations-idempotent]]
