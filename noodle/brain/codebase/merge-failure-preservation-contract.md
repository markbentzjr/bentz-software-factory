# Merge Failure Preservation Contract

- Unmerged cook branches and worktrees are recovery data until a merge succeeds or a human explicitly rejects the work.
- Dirty-root guard refusals, merge conflicts, merge command failures, and cancellation are distinct failure kinds; do not collapse them into generic `exit status 1` handling.
- `worktree_preservation` stage metadata is the durable recovery record: order ID, stage index, branch, worktree path, head commit, failure kind, remote refs, and cancellation checkpoint when present.
- Cancellation or restart-interrupted dispatch with a dirty worktree writes a recovery checkpoint under `.noodle/recoveries/` containing a binary patch, non-ignored untracked files, and `recovery.json`.
- Merge-conflict metadata must be written before parking pending review; otherwise canonical/projection parity can lose the recovery record.
- Retries that see preservation metadata must not reset the worktree and must tell the new cook to reuse the preserved branch/worktree instead of restarting implementation.
- A retry with no preservation metadata must inspect the worktree first. Park it if dirty; never run `git checkout .` or `git clean -fd` on dirty state.
- Treat a failed `stash pop` as a merge failure even after a successful rebase. Do not merge the root branch or remove the cook worktree until all stashed changes restore cleanly.
- Restart recovery must carry the latest attempt's session ID into its synthetic cook so `spawn.json` can restore remote sync branch identity. Record a known `origin/<branch>` head when available.
- Preservation checkpoint and metadata write failures are hard errors. Do not forward or retry work as if recovery metadata had been saved.
- The dirty-root merge guard protects pre-existing tracked changes only; untracked root files are intentionally outside its check.

See also [[codebase/worktree-prune-patch-equivalence]], [[codebase/worktree-create-errors-must-include-git-stderr]], [[principles/fix-root-causes]]
