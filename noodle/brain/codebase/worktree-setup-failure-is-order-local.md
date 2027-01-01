# Worktree setup failures stay order-local

- `Loop.Cycle` treats errors from `spawnPlannedCandidates` as system-hard. An unhandled `ensureWorktree` failure can stop the process and take down the API.
- A pending stage can point at an invalid `.worktrees/<name>` directory after session recovery. Quarantine preserves the directory by renaming it, but Windows can reject that rename while another process holds it.
- The lock can come from an agent descendant, such as an Android Emulator, after the recorded session process exits. See [[process-tree-ownership]].
- Validate reused managed worktrees. Quarantine invalid ghost directories before creating a fresh linked checkout.
- Handle worktree setup errors as stage-terminal failures before agent dispatch. Persist the failed stage, emit the stage-failed event, notify the scheduler, then continue other candidates.
- If Noodle cannot persist the stage failure, return the error. The loop cannot safely continue with unknown order state.
- Preserve locked worktree directories. Do not delete or reset them during recovery.
