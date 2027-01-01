# Adversarial review: PR #7 cancellation-preservation fix verification

## Intent

Preserve interrupted or failed cook implementation exactly enough to resume it. For draft PR #7 (`recovery/infra-preserve-unmerged-cook-branches`), the intended end state is: cancellation captures durable branch/session/head identity before irreversible kills; post-kill finalization cannot weaken that identity; corrupt spawn metadata fails closed rather than downgrading remote work to local-only preservation; every intentional force-kill path uses the same preserve-then-kill invariant; structured secrets are redacted even when embedded in multiply escaped JSON; and the earlier merge-preservation regressions remain fixed.

Reviewed head: `b9e649ea89b10bd4002eeb7cc5b9c56ee706e971` (`fix(worktree): redact multiply escaped JSON secrets`). The previously reviewed head was `07037a918e8b6d73799abf401971a3228d5c9243`, so the implementation stage did push new commits: `1d14c50 fix(loop): keep cancellation recovery identity monotonic` and `b9e649e fix(worktree): redact multiply escaped JSON secrets`. This review is non-merging: no implementation code was changed, and the PR was not merged, closed, marked ready, or otherwise mutated except for the review comment required by the order.

## Verdict: REJECT

The new commits fix several important happy paths, and the required suites pass. They do not yet establish the invariant the PR claims. The shared force-kill helper now removes the active cook before the session watcher's cancellation result can be applied, leaving direct-stop/killed orders in `active` state with no runner. Recovered/adopted sessions and orphaned recovered sessions still sit outside the preservation pipeline. Post-kill metadata degradation prevents the final dirty-work checkpoint refresh, and the redaction regex still leaks part of a JSON secret when the secret itself contains an escaped quote. These are concrete recovery or secret-boundary failures, not style objections.

Cross-model reviewer note: the adversarial-review skill requires reviewers to run through the opposite model CLI (`codex exec` or `claude -p`). Neither executable is installed or on PATH. I created `/tmp/adversarial-review.zG1HeP`; `command -v codex` and `command -v claude` both failed, `where.exe` produced no executable path, and no reviewer output files existed. I did not substitute same-model subagents and I do not claim panel consensus. The lenses below are direct Skeptic/Architect/Minimalist-style review frames backed by executable probes.

## Verification performed

At exact reviewed head `b9e649ea89b10bd4002eeb7cc5b9c56ee706e971`:

- `go test ./loop ./worktree -count=1` — passed (`ok github.com/poteto/noodle/loop` in 291.528s, `ok github.com/poteto/noodle/worktree` in 31.800s).
- `go vet ./loop ./worktree` — passed with no output.
- `git diff --check origin/main...HEAD` — passed.
- Focused cancellation-invariant tests — passed in 18.765s:
  - `TestCancellationFinalizationPreservesBaselineRemoteHead`
  - `TestAdoptedCancellationFinalizationRetainsDurableBaselineRemoteHead`
  - `TestControlStopKillCorruptSpawnMetadataFailsBeforeKill`
  - `TestControlStopKillUsesRuntimeDeliveryBranchWhenOlderSpawnMetadataOmitsIt`
  - `TestControlKillWritesPreKillCancellationBaseline`
  - `TestShutdownForceKillWritesCancellationBaseline`
  - `TestShutdownCorruptSpawnMetadataPreservesRemoteTombstoneBeforeKill`
  - `TestSteerRespawnWritesPreKillCancellationBaseline`
  - `TestControlAdvancePreservesActiveCookBeforeKill`
  - `TestControlStopKillPreservesDispatchKnownRemoteBranchBeforeTerminalSync`
  - `TestControlStopAllWritesCancellationPreservation`
- Focused preservation/merge regressions — passed (`loop` in 34.057s, `worktree` in 8.759s):
  - `TestUnpinnedRemoteMergeFailurePreservesIdentityThroughArchival`
  - `TestUnpinnedRemoteCompletionFailsBeforeMergingAndPreservesBranch`
  - `TestRequeuedRemoteMergeRetainsRemoteIdentity`
  - `TestIsBranchMergedChecksRemoteTrackingRef`
  - `TestMergeCookWorktreeEmitsStructuredCleanupWarnings`
  - `TestCancellationCheckpointCapturesUncommittedWork`
  - `TestRestartStaleRunningStagePreservesInterruptedCookWork`
  - `TestPreservedWorktreeRetrySkipsResetAndPromptsReuse`
  - `TestCommandErrorRedactsCredentialsAndSecrets`
  - `TestCommandErrorRedactsNestedEscapedJSONSecrets`
  - `TestMergeWithDirtyWorktree`
  - `TestMergeDirtyRootGuardPreservesBranch`
  - `TestMergeRemoteBranchRejectsUnexpectedHead`
  - `TestMergeRemoteBranchRefreshesRemoteHeadBeforeMerging`
  - `TestMergeStashPopConflictStopsBeforeRootMerge`
- Focused merge-lock regressions — passed in 6.768s:
  - `TestMergeLockAcquiredAndReleased`
  - `TestMergeLockReleasedOnError`
  - `TestReleaseMergeLockOwnership`
  - `TestActiveLockBlocksMerge`
- Temporary adversarial probes were added only for execution and then deleted. Four probes intentionally failed as evidence; one serializer-generated nested-redaction probe passed. No probe file remains in the worktree.

## Prior-blocker verification

1. **Post-kill finalization erasing a captured exact remote head:** fixed for the directly reported race. `TestCancellationFinalizationPreservesBaselineRemoteHead` deletes the remote ref and tracking ref inside `ForceKill`; the final record retained the exact pre-kill head. The adopted-durable-baseline variant also passed.
2. **Corrupt/unreadable spawn metadata failing open into local-only preservation:** substantially improved for active cooks. Corrupt spawn metadata now refuses `controlStopKill` before the kill, and shutdown writes a remote tombstone rather than silently calling the cook local. However Finding 2 shows recovered/adopted and orphaned sessions are still outside the invariant, and Finding 3 shows metadata degradation still prevents the post-kill mutable-state refresh.
3. **Direct kill, steer-respawn, shutdown cleanup, and advance sharing preserve-then-kill:** not fixed correctly. The named call sites now call the helper, but the helper itself breaks cancellation completion semantics (Finding 1), and recovered/adopted or orphaned sessions still bypass it (Finding 2).
4. **Doubly escaped embedded JSON secrets:** partially fixed. Serializer-generated one-level and doubly embedded JSON secrets were redacted in my probe, and the committed matrix passed without regressing flat JSON, YAML-like, camelCase, bearer, URL-credential, or one-level escaped forms. Finding 4 is a remaining escape-aware parsing hole.

## Findings

1. **high — the shared force-kill helper consumes the cancellation lifecycle and strands orders as active forever.**
   - Lens: Skeptic
   - Principle: fix-root-causes, prove-it-works, serialize-shared-state-mutations
   - References: `noodle/loop/control.go:365-384` force-kills, finalizes, calls `trackCookCompleted`, and deletes `activeCooksByOrder`; `noodle/loop/cook_completion.go:70-80` silently drops watcher results when the active cook no longer exists; `noodle/loop/cook_steer.go:16-24` now routes direct `kill` through that helper.
   - Executable probe: `TestPR7ProbeControlKillWatcherCancellationCompletesStage` started the production session watcher, called `controlKill`, waited for the watcher, and drained completions. It failed as evidence: the watcher result was dropped and the stage remained `Status:"active"` with no active cook. The stage contained cancellation metadata, but no `stage.failed`/cancellation transition, scheduler notification, retry, or terminal order state occurred.
   - Impact: direct `kill` was previously a plain force-kill that left the active handle in place, allowing the watcher to process cancellation. Routing it through the new helper is a regression. The same helper is also used by non-steerable `stop` and `stop-all`, so their metadata-only “success” hides a stuck active stage. Steer-respawn, supersession, and advance have legitimate reasons to suppress normal watcher completion, but cancellation-stop paths do not; one primitive cannot conflate those semantics.
   - Recommendation: split preserve-and-kill mechanics from completion policy. For user cancellation, either leave the active handle for the watcher and process `StageResultCancelled` through `handleCompletion`, or synchronously call the same failure transition before removing the handle. Use an explicit option for steer/advance/supersession paths that intentionally suppress normal cancellation. Add a regression asserting that direct kill does not leave an active stage with no active cook after watcher drain.

2. **high — recovered/adopted and orphaned sessions remain outside the preserve-then-kill invariant.**
   - Lens: Architect
   - Principle: boundary-discipline, foundational-thinking, serialize-shared-state-mutations
   - References: recovery stores live sessions only in `adoptedTargets`/`adoptedSessions` at `noodle/loop/reconcile.go:145-164`; shutdown preserves only `activeCooksByOrder` at `noodle/loop/cancellation_preservation.go:219-223` and `noodle/loop/loop.go:199-215`; adopted sessions are terminated through raw PID helpers at `noodle/loop/loop.go:278-287`; orphaned recovered sessions are directly force-killed at `noodle/loop/reconcile.go:126-143`.
   - Executable probe: `TestPR7ProbeShutdownPreservesAdoptedSessionBeforeTermination` created an adopted-session mapping, a live PID-backed session, and active order state, then invoked `Shutdown`. It failed as evidence: no worktree preservation metadata was written (`Extra` was nil). The probe also exposed a related lifecycle defect: with no active (non-adopted) sessions, `waitForActiveSessionExit` returns immediately, so shutdown returns before the adopted-session force-kill escalation can run; the probe process exited only naturally after its full timeout.
   - Impact: restart-recovered work is the exact vulnerable population this PR is meant to protect. If shutdown termination succeeds, the loop can kill recovered work without a durable baseline. If it does not succeed, shutdown can also leave the adopted process behind because escalation is gated only on active sessions. Separately, an orphan classification caused by missing or damaged order state leads to an immediate force-kill with no tombstone at all.
   - Recommendation: represent adopted sessions as first-class cook/recovery handles at adoption time, including runtime, order, stage, worktree, and delivery identity; preserve them before any shutdown termination and include them in shutdown wait/escalation. For orphaned recovered sessions, either fail closed and leave the session running or write a durable tombstone containing session, runtime, branch inference, prompt/order clues, and the reason no canonical order could be attached before force-killing.

3. **medium — metadata degradation during finalization prevents the post-kill dirty-work checkpoint refresh.**
   - Lens: Skeptic
   - Principle: fix-root-causes, prove-it-works
   - References: `noodle/loop/cancellation_preservation.go:39-51` copies the old preservation record and returns before fresh inspection when metadata parsing fails; `noodle/loop/cancellation_preservation.go:190-204` only writes a checkpoint when that copied record is already dirty.
   - Executable probe: `TestPR7ProbeFinalizationMetadataCorruptionStillCapturesFinalDirtyCheckpoint` started with a clean worktree, wrote a final tracked edit and corrupted `spawn.json` inside `ForceKill`, then completed `controlStopKill`. It failed as evidence: the final record had `Dirty:false`, `CheckpointPath:""`, and `MetadataError:"read spawn delivery metadata: parse spawn metadata: unexpected end of JSON input"`; the final pre-kill write was not checkpointed.
   - Impact: the implementation correctly preserves immutable identity from the baseline, but it abandons independent mutable-state inspection even though local worktree inspection does not depend on spawn metadata. The exact final write race is narrow, yet it is the same kill boundary this PR is trying to make safe.
   - Recommendation: treat identity-metadata failure as degradation, not as a reason to skip post-kill worktree inspection. Build a fresh record even when spawn metadata fails, merge immutable identity monotonically from the baseline, refresh dirty/head state, and write the checkpoint while appending `MetadataError`.

4. **medium — escaped JSON redaction leaks the suffix of a secret containing an escaped quote.**
   - Lens: Skeptic
   - Principle: boundary-discipline, prove-it-works
   - References: the regex-only escaped-secret matcher at `noodle/worktree/merge_failure.go:66-80`, especially `escapedKeySecretPattern` at line 71.
   - Executable probe: `TestPR7ProbeRedactsEscapedQuoteInsideSecret` used input shaped as `nested: {\"access_token\":\"probe-before\\\"probe-after\"}`. It failed as evidence; output was `nested: {\"access_token\":\"***\\\"probe-after\"}`, leaking `probe-after`. In contrast, `TestPR7ProbeRedactsSerializerGeneratedNestedJSON` passed for serializer-generated one-level and doubly embedded access/refresh/client secrets.
   - Impact: JSON string values may legally contain escaped quotes, and passwords/client secrets are not guaranteed to be token-shaped alphanumeric strings. The current regex treats the first escaped quote inside the value as the closing delimiter, so it redacts only the prefix and leaves the suffix in durable merge diagnostics.
   - Recommendation: stop using a single regex as the JSON boundary parser. Implement escape-aware scanning (track quote state and backslash parity) or normalize/parse nested JSON strings before applying key-based redaction. Add matrix cases for quotes and backslashes inside secret values in addition to the existing nesting-depth matrix.

5. **low — remote branch identity is hard-coded by runtime name instead of bounded by runtime capability/metadata contracts.**
   - Lens: Architect/Minimalist
   - Principle: boundary-discipline, redesign-from-first-principles
   - References: `remoteDeliveryBranchForRuntime` in `noodle/loop/cancellation_preservation.go` hard-codes `devin` and `sprites` to `noodle/<session>`; `noodle/internal/rtcap/registry.go` separately models remote-sync capability and marks `cursor` as remote-sync capable while marking `sprites` as not remote-sync capable.
   - Impact: this works for the two currently exercised dispatchers, but it creates a second runtime classification source that can drift from the capability registry and dispatcher metadata contract. It is not a ship blocker because cursor is not wired as a production dispatcher here and committed devin/sprites tests pass.
   - Recommendation: either make branch delivery mandatory dispatcher metadata and use runtime fallback only as a documented legacy repair path, or centralize remote-sync/branch semantics in one runtime capability contract shared by dispatch, merge, cancellation, and recovery.

## Regression inspection

- **Dirty-root protection:** no regression found. `TestMergeDirtyRootGuardPreservesBranch` and the full worktree suite passed.
- **Cancellation checkpoints:** the committed clean-path checkpoint tests passed, but Finding 3 proves checkpoint refresh still degrades under metadata corruption at the kill boundary.
- **Retry behavior:** no direct regression found. `TestPreservedWorktreeRetrySkipsResetAndPromptsReuse` passed, and normal spawn does not seed the new cook with stale preservation merely because retry metadata exists.
- **Merge locking:** no regression found. Focused lock acquisition/release, stale/active lock, and error-release tests passed.
- **Branch preservation:** local dirty-worktree preservation remains covered and passed. No new cleanup-before-preservation path was found in the diff.
- **`origin/<branch>` ancestry:** no regression found. `TestIsBranchMergedChecksRemoteTrackingRef` passed.
- **Fail-closed semantics:** improved for active corrupt-spawn cancellation, but incomplete for adopted/orphaned recovery and still harmful to post-kill mutable-state capture (Findings 2-3).
- **Unpinned remote failure recovery:** no regression found. The unpinned remote archival and completion fail-closed regressions passed.
- **Force-kill identity preservation:** exact-head monotonicity passed for the originally reported remote-ref deletion race, but the lifecycle and adoption gaps above mean the invariant is not yet system-wide.
- **Stop-all preservation:** metadata is written and the committed test passes; however Finding 1 means stop-all can leave stages active with no runner after watcher completion is dropped.
- **Production quiet-mode visibility:** no regression found. `TestMergeWithDirtyWorktree` proves quiet mode returns structured preservation warnings, and `TestMergeCookWorktreeEmitsStructuredCleanupWarnings` proves those warnings reach durable loop events.

## What went well

- The implementation stage did push new commits; this was not a stale-head review.
- Exact remote-head monotonicity is materially better: the pre-kill baseline now survives deletion of the remote ref during finalization.
- Corrupt spawn metadata in an active remote cook now fails before the kill instead of silently writing local-only metadata, and shutdown writes a remote tombstone with explicit degradation evidence.
- Direct kill, steer-respawn, advance, supersession, stop-all, and active shutdown cleanup now at least converge on one helper rather than each performing a bare force-kill.
- Serializer-generated multiply escaped JSON secrets are redacted, and existing flat/YAML/camelCase/bearer/URL forms did not regress in the committed or probe matrices.
- Dirty-root protection, merge locking, remote exact-head validation, unpinned-remote recovery, branch ancestry, retry preservation, and quiet-mode visibility all passed focused or full-suite verification.

## Lead judgment

1. **Accept as high.** The probe uses the production watcher/completion boundary and shows a stuck active stage, not merely missing cosmetic status. Even if some stop semantics were already flawed before this commit, routing direct `kill` through the detaching helper is a new regression and the shared primitive now codifies the wrong completion policy.
2. **Accept as high.** The adopted-session probe did not prove a successful kill because shutdown returned before escalation; that makes the boundary worse, not better. Either outcome violates shutdown recovery expectations: no baseline before termination or no actual cleanup. The orphan direct force-kill is also a concrete bypass in the same recovery boundary.
3. **Accept as medium.** The final write race is narrow and the worktree itself usually remains present, so this is not as severe as identity loss. It is still a proven failure of the finalizer's stated job and should be fixed while the cancellation pipeline is open.
4. **Accept as medium.** The doubly escaped blocker itself is fixed for ordinary token values, but JSON permits escaped quotes inside strings and the regex leaks a suffix. Because this PR owns secret redaction at a durable diagnostic boundary, the incomplete parser should be corrected rather than layered with more regexes.
5. **Accept as low.** This is architectural drift rather than an immediate production break. I would not block solely on it, but it should not expand.

I reject the potential objection that these are only theoretical edge cases: Findings 1-4 each come from executable probes at the reviewed head. I also reject any implication of cross-model panel consensus; no opposite-model CLI was available. The direct evidence is nevertheless sufficient to keep PR #7 draft and unmerged.
