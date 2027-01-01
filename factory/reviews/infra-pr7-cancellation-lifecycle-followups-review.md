# Adversarial review: PR #7 cancellation lifecycle follow-ups

## Intent

Preserve interrupted or failed cook implementation exactly enough to resume it. For draft PR #7 (`recovery/infra-preserve-unmerged-cook-branches`), the intended end state is: cancellation captures durable branch/session/head identity before irreversible kills; post-kill finalization cannot weaken that identity; corrupt spawn metadata fails closed or produces explicit degraded tombstones; every intentional force-kill path uses one preserve-then-kill invariant; recovered/adopted and orphaned sessions are inside that invariant; structured secrets remain redacted when embedded in escaped JSON; and the earlier dirty-root, merge-locking, exact-head, retry, and merge-preservation protections do not regress.

Reviewed head: `aaa23a6120696e711b5cc920047c7e47b2f26275` (`docs(brain): record adopted cancellation recovery invariants`). This is the exact remote PR head reported by GitHub at review time. The previously rejected head was `b9e649ea89b10bd4002eeb7cc5b9c56ee706e971`; the new implementation commits are `90518b0`, `6f38ab3`, and `aaa23a6`.

This review is non-merging. I did not edit implementation code, merge, close, mark ready, enable auto-merge, or mutate PR state. Temporary probe files were created only to execute adversarial cases and were deleted afterward; the review worktree was clean before this artifact was written.

## Verdict: REJECT

The new implementation fixes several important parts of the last rejection: active direct-kill watcher completion, metadata-corruption dirty checkpoint refresh, normal adopted-session shutdown baselines, orphan tombstones, and escaped-quote JSON redaction. It still does not establish the claimed lifecycle invariant. Recovered sessions attached to an order with no active stage can be dropped with no tombstone and marked recovery-complete, normal kill/stop-all controls still cannot cancel adopted cooks at all, shutdown escalation still bypasses post-stop finalization/checkpointing, and the project architecture gate now fails because `loop/reconcile.go` exceeds the hard 1000-line limit.

## Cross-model reviewer status

The adversarial-review skill requires reviewers to run through the opposite model CLI (`codex exec` or `claude -p`) and forbids same-model subagent substitutes. I created `/tmp/adversarial-review.eAef6H`; `command -v codex` and `command -v claude` both returned missing, `where.exe` also found neither executable, and no `skeptic.md`, `architect.md`, or `minimalist.md` output file existed. `reviewer_cli=unavailable`. I therefore do not claim cross-model panel consensus. The findings below are direct Skeptic/Architect/Minimalist-style review judgments backed by code inspection and executable probes.

## Verification performed

At exact head `aaa23a6120696e711b5cc920047c7e47b2f26275`:

- `go test ./loop ./worktree -count=1` — passed (`ok loop` in 302.201s, `ok worktree` in 38.047s).
- `go vet ./loop ./worktree` — passed with no output.
- `go test ./dispatcher ./internal/reducer ./internal/state -count=1` — passed (`dispatcher` 42.203s, `reducer` 0.439s, `state` 0.524s).
- Focused lifecycle/preservation regression selection — passed (`loop` 45.473s):
  - `TestControlKillWatcherCancellationCompletesStage`
  - `TestCancellationFinalizationMetadataCorruptionStillCapturesDirtyCheckpoint`
  - `TestRecoverAdoptedSessionsBuildsFirstClassRecoveryHandle`
  - `TestShutdownPreservesAdoptedSessionBeforeTermination`
  - `TestShutdownPreservesMetadataOnlyAdoptedSessionMapping`
  - `TestShutdownPreservesAdoptedRemoteTombstoneWhenSpawnMetadataCorrupt`
  - `TestShutdownCorruptSpawnMetadataPreservesRemoteTombstoneBeforeKill`
  - `TestCancellationCheckpointCapturesUncommittedWork`
  - `TestRestartStaleRunningStagePreservesInterruptedCookWork`
  - `TestPreservedWorktreeRetrySkipsResetAndPromptsReuse`
  - `TestUnpinnedRemoteCompletionFailsBeforeMergingAndPreservesBranch`
  - `TestRequeuedRemoteMergeRetainsRemoteIdentity`
  - `TestUnpinnedRemoteMergeFailurePreservesIdentityThroughArchival`
  - `TestMergeCookWorktreeEmitsStructuredCleanupWarnings`
  - `TestIsBranchMergedChecksRemoteTrackingRef`
- Focused worktree regression selection — passed (`worktree` 8.990s):
  - `TestMergeDirtyRootGuardPreservesBranch`
  - `TestMergeRemoteBranchRejectsUnexpectedHead`
  - `TestMergeRemoteBranchRefreshesRemoteHeadBeforeMerging`
  - `TestMergeLockAcquiredAndReleased`
  - `TestMergeStashPopConflictStopsBeforeRootMerge`
  - `TestMergeLockReleasedOnError`
  - `TestReleaseMergeLockOwnership`
  - `TestActiveLockBlocksMerge`
  - `TestMergeWithDirtyWorktree`
  - `TestCommandErrorRedactsNestedEscapedJSONSecrets`
  - `TestCommandErrorRedactsEscapedQuotesAndBackslashesInsideJSONSecrets`
- `git diff --check origin/main...HEAD` — passed.
- `sh scripts/lint-arch.sh` — **failed**: one hard error, `loop/reconcile.go` is 1027 lines and exceeds the 1000-line architecture limit; ten pre-existing warnings were also reported.
- Full `pnpm check` was not run because this isolated worktree has no installed `node_modules` or UI build artifacts. The architecture gate is part of `pnpm check` and fails independently.

## Prior-blocker verification

1. **Shared force-kill helper consuming watcher cancellation:** fixed for the reported active-cook path. `TestControlKillWatcherCancellationCompletesStage` now passes with the production watcher/completion boundary; ordinary `kill`, non-steerable stop, and stop-all leave the handle for watcher completion instead of stranding the stage active.
2. **Recovered/adopted and orphaned sessions outside preserve-then-kill:** only partially fixed. Normal active-order adoption now builds a first-class handle, shutdown writes a baseline before termination, and orphaned sessions with no order receive a tombstone before force-kill. Findings 1 and 2 show the invariant is still not system-wide.
3. **Metadata degradation blocking final dirty checkpoint refresh:** fixed for the reported active control-kill path. The focused corruption test passed and showed `Dirty:true`, a checkpoint path, metadata degradation, and monotonic remote identity. Finding 4 shows shutdown still does not run the post-stop checkpointing pipeline.
4. **Escaped JSON secret suffix containing an escaped quote:** fixed for the reported shape and additional serializer-generated quote/backslash cases. The committed redaction matrix passed.
5. **Runtime branch inference hard-coded separately from capability contracts:** still present, though now documented as a bounded legacy repair fallback rather than a general capability classification. This remains a low-severity architectural drift risk, not a blocker.

## Findings

1. **high — recovered sessions for orders with no active stage are neither adopted nor orphan-preserved, and terminal completion drops them recovery-complete with no tombstone.**
   - Lens: Skeptic/Architect
   - Principle: fix-root-causes, boundary-discipline, serialize-shared-state-mutations
   - References: `noodle/loop/reconcile.go:134-191` treats mere order existence as adoptable and writes `adoptedTargets` before knowing whether a recovery handle exists; `noodle/loop/adopted_helpers.go:46-49` returns unprocessable when the order has no active/pending/merging stage; `noodle/loop/cook_completion.go:436-445` drops unprocessable adopted sessions and `dropAdoptedTarget` writes the recovery-complete marker.
   - Executable probe: `TestPR7ProbeRecoveredSessionWithoutActiveStageIsNotLeaked` used a failed order with a failed stage and a live recovered runtime session. It failed as evidence: `adoptedCooks` was empty, `adoptedTargets` contained the order/session mapping, no tombstone was written, and the session was neither adopted nor stopped. A second probe, `TestPR7ProbeTerminalRecoveredSessionWithoutActiveStageIsNotDroppedUnpreserved`, then wrote terminal `meta.json` and called the production adopted-completion collector. It failed as evidence: the loop logged `adopted session dropped`, removed the adopted target, and no `.noodle/recoveries/orphaned-session-<id>.json` tombstone existed.
   - Impact: this is the exact recovery population PR #7 is meant to protect. A crashed or inconsistent order can leave a live Devin/process session associated with a failed or otherwise stageless order. Once that session exits, the loop marks recovery complete and discards the only recovery handle without preserving branch, head, worktree, prompt, or tombstone identity. Remote work can be re-orphaned even though it was visible to recovery.
   - Recommendation: classify “order exists but has no attachable active stage” as orphaned/unattachable recovery, not successful adoption. Before dropping or killing, write the same durable tombstone/preservation record used for missing orders; only write the recovery-complete marker after a durable preservation decision exists. Add production-shaped failed-order live and terminal recovery regressions.

2. **high — adopted cooks remain outside normal kill and stop-all cancellation control.**
   - Lens: Skeptic/Architect
   - Principle: fix-root-causes, boundary-discipline, prove-it-works
   - References: `noodle/loop/control.go:311-324` builds stop-all only from `activeCooksByOrder`; `noodle/loop/cook_steer.go:16-27` searches only `activeCooksByOrder` and returns `session not found`; the new first-class handles live in `cooks.adoptedCooks` but no control path reads them.
   - Executable probe: `TestPR7ProbeStopAllIncludesAdoptedCook` placed the production-shaped cook only in the adopted maps and called `controlStopAll`; it failed as evidence because the session remained `running`. `TestPR7ProbeControlKillIncludesAdoptedCook` called `controlKill` with the adopted session ID; it failed as evidence with `err=session not found` and status still `running`.
   - Impact: restart-recovered cloud/local work is visible enough to block dispatch and shut down, but the operator cannot intentionally cancel it through the normal control plane. No cancellation baseline, finalization, checkpoint, or terminal transition occurs because the kill never starts. This leaves the prior “adopted sessions outside preserve-then-kill” blocker unresolved for the main user cancellation paths.
   - Recommendation: make control resolution operate on a single cancellation-capable cook registry that includes adopted handles, or explicitly mirror adopted handles into the active-control path. Route both stop-all and targeted kill through the same watcher-completion policy used for active cooks, with regressions proving preservation metadata and terminal completion.

3. **high — the mandatory architecture gate fails at the new head.**
   - Lens: Minimalist/Architect
   - Principle: boundary-discipline, subtract-before-you-add, encode-lessons-in-structure
   - References: `noodle/loop/reconcile.go` is now 1027 lines; `scripts/lint-arch.sh` treats files over 1000 lines as an error. The file grew from 876 lines at rejected head `b9e649e` to 1027 lines at `aaa23a6` as orphan/adoption recovery was added inline.
   - Executable evidence: `sh scripts/lint-arch.sh` exited 1 with `[ARCH][ERROR] loop/reconcile.go:1027 — File exceeds 1000 lines`.
   - Impact: `lint:arch` is part of the project’s documented `pnpm check` gate, so the PR cannot honestly claim full verification. The failure is also a structural signal: orphan tombstoning, adoption reconstruction, stale-stage recovery, failed-order archival, merge recovery, and adopted-target refresh are being accumulated in one module exactly while lifecycle invariants are becoming more subtle.
   - Recommendation: split adoption/orphan recovery and merge reconciliation into focused modules before adding more lifecycle branches. Keep the gate green rather than treating the hard limit as optional.

4. **medium — shutdown force-kill still bypasses post-stop finalization and dirty-work checkpointing.**
   - Lens: Skeptic
   - Principle: fix-root-causes, prove-it-works
   - References: `noodle/loop/cancellation_preservation.go:174-220` defines the baseline/finalizer contract, but `forceKillCookDuringShutdown` at `noodle/loop/cancellation_preservation.go:227-232` only persists a baseline and calls `ForceKill`; `noodle/loop/loop.go:207-222` can terminate sessions gracefully without any finalizer, and `noodle/loop/loop.go:368-374` force-kills adopted sessions through raw `session.ForceKill` rather than even the shutdown helper.
   - Executable probe: `TestPR7ProbeShutdownForceKillWritesDirtyCheckpoint` created a real linked dirty worktree and invoked `forceKillCookDuringShutdown`. It failed as evidence: the durable record had `Dirty:true` but `CheckpointPath:""`.
   - Impact: writes made during the graceful-termination window or immediately before forced shutdown are reflected only by the still-present worktree, not by the checkpoint artifact the cancellation pipeline is supposed to produce. Adopted sessions are worse because escalation bypasses even the helper-level refresh. Restart reconciliation may later inspect the same worktree if it survives, so this is not as severe as identity loss, but it is still a proven hole in the stated checkpoint contract.
   - Recommendation: implement a shutdown-specific completion/finalization step after terminate/force-kill escalation for both active and adopted cooks. At minimum, checkpoint dirty state immediately before the first irreversible termination and again after forced escalation when possible; add real-git regressions for both populations.

5. **low — runtime branch inference remains a second, hard-coded delivery-classification source.**
   - Lens: Architect/Minimalist
   - Principle: boundary-discipline, redesign-from-first-principles
   - References: `remoteDeliveryBranchForRuntime` in `noodle/loop/cancellation_preservation.go:153-168` still hard-codes `devin` and `sprites` to `noodle/<session>` while runtime capability metadata lives elsewhere.
   - Impact: the new comment correctly narrows this to a legacy repair fallback, and current dispatcher tests pass. It is not a blocker, but the duplication can drift when another remote delivery runtime is added.
   - Recommendation: centralize future remote-delivery identity in dispatcher/runtime metadata and keep this fallback bounded to legacy sessions.

## Regression inspection

- **Dirty-root protection:** no regression found. The dirty-root guard test passed in the focused selection and the full worktree suite passed.
- **Merge locking:** no regression found. Lock acquisition/release, active-lock contention, stale/ownership, and error-release coverage passed.
- **Remote exact-head validation:** no regression found. Head mismatch rejection, fetch refresh, and remote-tracking ancestry tests passed.
- **Cancellation checkpoints:** ordinary cancellation checkpoint tests passed, including the metadata-corruption final-write case. Shutdown checkpointing remains incomplete under Finding 4.
- **Retry preservation:** no direct regression found. Preserved-worktree retry reuse/reset protection passed.
- **Branch preservation:** no new cleanup-before-preservation path found in the inspected diff; dirty-worktree successful-merge coverage passed.
- **`origin/<branch>` ancestry:** no regression found. `TestIsBranchMergedChecksRemoteTrackingRef` passed.
- **Fail-closed metadata behavior:** improved for active cooks and normal adopted shutdown tombstones, but incomplete for unattachable recovered orders under Finding 1.
- **Unpinned remote failure recovery:** no regression found. Focused archival/completion fail-closed tests passed.
- **Stop-all preservation:** ordinary active-cook stop-all preservation and watcher completion passed. Adopted stop-all remains absent under Finding 2.
- **Redaction:** flat, URL, bearer, YAML-like, camelCase/snake_case, nested escaped JSON, doubly embedded JSON, and escaped quote/backslash secret-value matrices passed. No redaction regression was found.
- **Production quiet-mode visibility:** no regression found. Structured dirty-worktree warnings remain covered.

## What went well

- The implementation stage did push new commits and directly addressed the prior review rather than re-requesting review of a stale head.
- Direct active-cook cancellation now preserves watcher-owned terminal completion instead of stranding stages active without runners.
- Exact remote identity monotonicity and metadata-corruption checkpoint refresh are materially stronger.
- Normal adopted sessions now have first-class recovery handles and shutdown baselines; orphaned sessions with no order at least receive a durable tombstone before force-kill.
- Escape-aware JSON redaction is a real improvement over regex-only delimiter matching and handles the previously demonstrated escaped-quote suffix leak.
- Most prior merge, dirty-root, lock, retry, exact-head, and redaction regressions remain green.

## Lead judgment

1. **Accept as high.** The probe uses production recovery and adopted-completion boundaries, not a contrived helper call. Dropping a terminal recovered session while writing the recovery-complete marker is exact recovery-evidence loss.
2. **Accept as high.** The probes show the normal operator cancellation surface cannot even address adopted sessions. The implementation therefore does not satisfy the broad preserve-then-kill invariant for recovered work, even though shutdown-specific handling improved.
3. **Accept as high.** This is not a subjective style preference: the project’s own required architecture gate fails. I would not accept “only one line over” as a reason to ignore a hard structural check that was green at the prior head.
4. **Accept as medium.** The worktree usually remains present, so this is not immediate data destruction. It still violates the checkpoint contract and leaves a write race during shutdown termination.
5. **Accept as low.** This is architectural drift rather than a current production break and should not by itself block the PR.

I reject the objection that the remaining cases are only theoretical: Findings 1, 2, and 4 each come from executable probes at the reviewed head, and Finding 3 is direct gate output. I also reject any implication of cross-model panel consensus because neither required external CLI exists in this environment. The direct evidence is sufficient to keep PR #7 draft and unmerged.
