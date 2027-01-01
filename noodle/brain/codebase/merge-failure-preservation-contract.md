# Merge Failure Preservation Contract

- Unmerged cook branches and worktrees are recovery data until a merge succeeds or a human explicitly rejects the work.
- Dirty-root guard refusals, merge conflicts, merge command failures, and cancellation are distinct failure kinds; do not collapse them into generic `exit status 1` handling.
- `worktree_preservation` stage metadata is the durable recovery record: order ID, stage index, branch, worktree path, head commit, failure kind, remote refs, and cancellation checkpoint when present.
- Cancellation or restart-interrupted dispatch with a dirty worktree writes a recovery checkpoint under `.noodle/recoveries/` containing a binary patch, non-ignored untracked files, and `recovery.json`.
- Merge-conflict metadata must be written before parking pending review; otherwise canonical/projection parity can lose the recovery record.
- Retries that see preservation metadata must not reset the worktree and must tell the new cook to reuse the preserved branch/worktree instead of restarting implementation.

See also [[codebase/worktree-prune-patch-equivalence]], [[codebase/worktree-create-errors-must-include-git-stderr]], [[principles/fix-root-causes]]
