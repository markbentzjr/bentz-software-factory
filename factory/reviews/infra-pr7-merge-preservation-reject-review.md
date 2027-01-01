# Adversarial review: PR #7 merge-preservation reject-fix verification

## Intent

Preserve interrupted or failed cook implementation exactly enough to resume it: remote restart recovery must retain the exact session/branch/head identity and merge only the pinned `origin/<branch>` head; successful local cleanup must not silently destroy dirty cook work; cancellation metadata must be written transactionally enough that a crash does not strand the only recovery handle; and structured secrets must not leak through command diagnostics. The review target is draft PR #7, `recovery/infra-preserve-unmerged-cook-branches`, reviewed at `7a9318c5515c1615cc142623b08a3aaa1af3a7dc` after fix commits `7c5c64f`, `b8a8625`, `4a882ed`, and `7a9318c`. This review does not implement or merge anything.

## Verdict: REJECT

The branch fixes several previously demonstrated failures and its committed regression tests pass, but direct executable probes still reproduce two high-severity recovery-handle failures. Remote merge fail-closed handling can erase the only durable branch locator and then startup failure archival can delete the remaining canonical order. Force-kill cancellation paths can finalize and remove the cook before terminal remote-sync metadata exists, losing the remote delivery-branch identity that was already known at dispatch. The PR should remain draft until those paths are fixed and covered by production-shaped regression tests.

Cross-model reviewer note: the adversarial-review skill requires reviewers to run through the opposite model CLI (`codex exec` or `claude -p`). Neither CLI is installed or on PATH in this environment, so no external reviewer output files could be produced. I did not substitute same-model subagents and I do not claim panel consensus. The findings below are direct Skeptic/Architect/Minimalist-style inspection plus executable probes.

## Verification performed

At reviewed head `7a9318c5515c1615cc142623b08a3aaa1af3a7dc`:

- `go test ./loop ./worktree -count=1` — passed (`ok loop`, `ok worktree`).
- `go vet ./loop ./worktree` — passed.
- `go test ./internal/reducer ./internal/state -count=1` — passed.
- Focused regression tests for restart recovery, remote-head mismatch/refresh, cancellation metadata failure injection, dirty-worktree merge cleanup, and stash-pop conflict — passed.
- `git diff --check` — passed.
- Temporary adversarial probe tests were added only for execution and deleted afterward. Three probes intentionally failed as evidence; no probe or implementation file remains in the working tree.

## Findings

1. **high — fail-closing an unpinned remote merge drops the branch identity, and startup archival can then delete every remaining canonical recovery reference.**
   - Lens: Skeptic
   - Principle: fix-root-causes, prove-it-works, serialize-shared-state-mutations
   - References at reviewed head: `noodle/loop/reconcile.go:460-478` detects a remote merging stage with no exact head and calls `failMergingStage` with a generic reason; `noodle/loop/reconcile.go:597-617` constructs a synthetic failure cook with no preservation record, and `noodle/loop/schedule_recovery.go:283-328` writes only failure/kind/preservation extras that exist on that cook, so the merge branch/head are absent from `failure_reason` and from structured failure metadata; `noodle/internal/reducer/reducer.go:271-273` marks the stage failed and sets `stage.Merge = nil`; `noodle/internal/projection/types.go:47-59` has no merge-recovery field outside `Extra`; `noodle/loop/reconcile.go:353-363` removes failed non-schedule orders during startup reconciliation; `noodle/loop/state_orders.go:34-46` syncs that deletion into canonical state; `noodle/loop/canonical_checkpoint.go:349-364` deletes canonical orders absent from `orders.json`.
   - Why this is current production behavior, not only legacy compatibility: `mergeLifecyclePayload` writes `merge_head` only if `remoteBranchHead` succeeds (`noodle/loop/cook_merge.go:106-118`), while `remoteBranchHead` intentionally converts `ls-remote` failure or no matching ref into an empty string (`noodle/loop/cook_merge.go:125-139`). A transient network/origin failure at completion can therefore create a remote merging stage whose branch is known but whose exact head is absent.
   - Executable probe: `TestPR7ProbeUnpinnedRemoteMergeFailurePreservesBranchIdentity` constructed that state and called `reconcileMergingStage`. It failed as evidence: the stage became `status=failed`, `merge=nil`, and `Extra` contained only `failure_at` and the generic reason `remote merging stage missing exact remote head after crash`; neither the remote branch nor the expected/last-known head survived as a recovery handle.
   - Impact: the fail-closed merge decision is correct, but the implementation fails downward into evidence destruction. The physical remote branch may still exist, yet the system deletes the structured pointer needed to discover it. On the next startup the failed order is archived out of `orders.json`, causing the canonical order and its attempts/session metadata to be deleted as well. This recreates the orphaning failure mode the PR is meant to eliminate.
   - Recommendation: never enter remote `merging` without a pinned head; if the head cannot be resolved, fail before publishing merge lifecycle metadata and retain the branch as ordinary attempt metadata. If a corrupt/unpinned merging stage is encountered, preserve `merge_branch`, `merge_head` if present, worktree/session identity, and the original merge recovery node in a failed-stage preservation record or tombstone before clearing terminal state. Do not archive/delete failed orders that carry unresolved merge-preservation metadata until a durable scheduler handoff exists. Add a regression test that runs reconciliation through failure and then startup archival, not just the first transition.

2. **high — force-kill cancellation finalizes metadata before terminal remote-sync state exists, then suppresses the later watcher completion that would have seen it.**
   - Lens: Architect
   - Principle: boundary-discipline, foundational-thinking, serialize-shared-state-mutations
   - References: Devin Cloud knows the delivery branch at dispatch (`noodle/dispatcher/devin_cloud_dispatcher.go:145` and `165-174`), but `spawn.json` gains the `sync` field only when the terminal session path runs (`noodle/dispatcher/devin_cloud_session.go:373-414`, `noodle/dispatcher/sprites_session.go:108-128`, `noodle/dispatcher/sprites_dispatcher.go:402-425`). Loop merge-mode discovery reads only that terminal `sync` field and otherwise falls back to local (`noodle/loop/cook_merge.go:78-83`, `144-168`). `controlStopKill` force-kills, immediately finalizes, tracks completion, and deletes the active cook (`noodle/loop/control.go:349-365`); `cancelSupersededCook` does the same (`noodle/loop/loop_cycle_pipeline.go:117-145`). The later watcher result is ignored because the order is no longer active (`noodle/loop/cook_completion.go:75-80`).
   - Executable probe: `TestPR7ProbeCancellationBeforeTerminalLosesRemoteBranchIdentity` modeled the real pre-terminal cancellation instant: `devin.json` already contained `sync_branch: noodle/cloud-session`, while `spawn.json` had no terminal `sync` field yet. `prepareCancellationPreservation` returned `mode="local" branch="" head=""` and the probe failed as evidence.
   - Impact: force-kill and supersession are exactly the cancellation paths where pre-kill baseline durability matters. They can checkpoint the local checkout but omit the remote delivery branch even though that branch identity is already known. For cloud/remote runtimes, the local checkout is often only the dispatch base; the authoritative work product, if already pushed, is on the remote branch. Deleting the active cook before terminal synchronization means the later metadata write cannot repair the incomplete preservation record.
   - Recommendation: make remote delivery-branch identity dispatch-time metadata, not terminal-only metadata. Persist it in canonical attempt state or in `spawn.json` when the session is created, and have cancellation preservation read that boundary-independent record. Force-kill paths should either wait for terminal synchronization before finalizing, or leave the active completion path responsible for finalization instead of immediately deleting the cook. Regression tests should model `devin.json` present + terminal `spawn.json sync` absent, then force-kill.

3. **medium — `stop-all` still bypasses the cancellation baseline/finalization pipeline entirely.**
   - Lens: Skeptic
   - Principle: serialize-shared-state-mutations, fix-root-causes
   - References: `controlStopAll` directly calls `ForceKill` for every active cook and does not call `persistCancellationBaseline` or `finalizeCancellationPreservation` (`noodle/loop/control.go:311-317`). The protected single-target path does both (`noodle/loop/control.go:349-365`).
   - Executable probe: `TestPR7ProbeStopAllWritesCancellationBaseline` failed as evidence: after `controlStopAll`, the session was killed but `extra=nil`; no baseline metadata had been written.
   - Impact: a watcher may later complete normally and write post-cancel metadata, but that is not transactional. A crash, shutdown, or watcher failure in the window after force-kill leaves restart recovery to infer what cancellation was supposed to preserve. This is the same class of race the fix commits explicitly try to close for `stop` and supersession, but the bulk path remains outside the invariant.
   - Recommendation: route every force-kill cancellation, including `stop-all` and shutdown emergency kills, through one shared preserve-then-kill pipeline. If best-effort emergency behavior is required, make the degradation explicit and durable rather than silent.

4. **medium — structured redaction still leaks escaped embedded JSON secrets.**
   - Lens: Skeptic
   - Principle: boundary-discipline, prove-it-works
   - References: redaction is regex-only in `noodle/worktree/merge_failure.go:66-78`.
   - Executable probe: `TestPR7ProbeRedactsCamelAndEscapedStructuredSecrets` failed as evidence. The camelCase/simple structured cases were redacted, but escaped embedded JSON survived in the diagnostic as `{\\\"access_token\\\":\\\"escaped-secret\\\"}`.
   - Impact: command output is wrapped into merge errors and then durable failure/scheduler text. Nested or escaped JSON is common when tools print a request/response payload inside another error message. The current fix improves flat JSON/YAML-like spellings but does not satisfy the security boundary for structured secrets.
   - Recommendation: add explicit escaped-quote structured-key patterns or, preferably, normalize/unescape nested JSON before redaction. Cover escaped JSON, camelCase, snake_case, YAML, URL credentials, and bearer/authorization forms in one regression matrix.

5. **low — dirty cook work is preserved after successful local merge, but production quiet mode suppresses the warning and the loop reports ordinary success.**
   - Lens: Minimalist
   - Principle: outcome-oriented-execution, prove-it-works
   - References: cleanup correctly collects warnings and avoids force deletion (`noodle/worktree/commands_cleanup.go:78-120`), and merge prints them only through `warnf` (`noodle/worktree/commands_merge.go:105-110`). The loop constructs the worktree app with `Quiet=true` (`noodle/loop/defaults.go:91-99`), and `Quiet` discards both stdout/stderr and suppresses `warnf` (`noodle/worktree/app.go:430-456`).
   - Evidence: the committed real-git test output demonstrates the intended warning when not quiet: `WARNING: preserved dirty worktree ... after merge; uncommitted or untracked changes were not discarded` and branch deletion can also fail. In production those warnings are not surfaced in the merge error because merge succeeded, nor in loop logs, nor in durable state.
   - Impact: this is not silent deletion — the high-severity data-loss fix is real — but it is silent non-cleanup. The stage advances as though cleanup happened while a dirty worktree and often its branch remain only as filesystem artifacts. Operators may not know recovery work exists.
   - Recommendation: return structured cleanup warnings from the worktree API or expose them independently of `Quiet`, and record preserved-dirty-worktree state in merge completion/failure metadata or logs.

## What went well

- The stash-pop conflict blocker is materially fixed. `TestMergeStashPopConflictStopsBeforeRootMerge` passed with real git state, and the merge flow now returns before the root merge if restoring stashed dirty work fails (`noodle/worktree/commands_merge.go:76-95`). The test also verified worktree retention, conflicted state retention, and stash checkpoint retention.
- Exact-head remote merge verification is materially improved. `MergeRemoteBranch` requires and revalidates `ExpectedHead`, and the focused unexpected-head and refresh-before-merge tests passed. `mergeCookWorktree` fails remote merges when no exact head is available rather than silently merging a moving branch (`noodle/loop/cook_merge.go:25-32`).
- Cancellation persistence is substantially better on the paths that were directly fixed. Focused failure-injection tests for baseline/finalization failure passed, and cancellation no longer force-cleans the worktree in the committed tests.
- Dirty local worktrees are no longer force-deleted after a successful merge. The real-git `TestMergeWithDirtyWorktree` passed and demonstrated preservation rather than force removal.
- URL/simple credential redaction and several structured key forms improved; the committed redaction test passed.

## Lead judgment

1. **Accept as high.** The probe directly reproduces loss of the structured recovery handle, and the archive/canonical deletion chain is plain control flow rather than speculation. Failing closed is correct; failing without evidence is not.
2. **Accept as high.** The probe models a state that necessarily exists before terminal synchronization. Because force-kill paths finalize and delete the active cook without synchronizing with that terminal write, the remote identity can be lost even though it was known at dispatch.
3. **Accept as medium.** The bulk cancellation path bypasses the very baseline mechanism introduced by the fix. A later watcher may often mask it, which is exactly why a race-focused regression is needed.
4. **Accept as medium.** Escaped nested JSON is a realistic diagnostic shape and the leaked spelling was directly observed.
5. **Accept as low.** The work is preserved, so this is not the original silent-deletion blocker, but the operational contract still claims successful cleanup while hiding preserved recovery state.

Reviewer-output failure is accepted as an environmental limitation, not silently omitted: no cross-model CLI verdict exists for this round. The executable evidence is nevertheless sufficient to keep PR #7 draft and unmerged.
