# Adopted Session Reconciliation

- Startup adoption must carry full lifecycle semantics, not just concurrency accounting — merge, backlog `done`, and order removal still apply.
- Recovered sessions with no matching order should have their process tree stopped only after a durable orphan tombstone records session, runtime, branch inference, prompt/order clues, and why canonical attachment failed; if tombstone persistence fails, leave the session running. Preserve the scheduler session even when it has no ordinary order.
- Oops sessions need the same adoption behavior; otherwise restarts spawn duplicate oops cooks.
- Startup reconcile must reset stale non-schedule stage statuses `active -> pending` when no session was recovered; otherwise orders become permanently busy.
- Session metadata repair: when canonical claims say a non-schedule session is terminal but PID liveness reports alive, treat as terminal and close the process. Keep scheduler sessions persistent.
- Loop maintenance should run monitor each cycle and bridge terminal `meta.json` statuses back into completion handling so stale active cooks are advanced/failed without waiting on `Done()`.
- Adopted sessions are cancellation-recovery handles, not just IDs: keep runtime/order/stage/worktree/delivery identity, preserve them before shutdown termination, and include them in shutdown wait/escalation. Direct user cancellation leaves terminal completion to the session watcher; only steer/advance/supersession paths suppress watcher completion explicitly.

See also [[codebase/worktree-gotchas]], [[codebase/tmux-shutdown-summary-buffer-race]], [[principles/fix-root-causes]]
