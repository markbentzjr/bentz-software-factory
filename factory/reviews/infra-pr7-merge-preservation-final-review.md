# Adversarial review: PR #7 merge-preservation remaining-fix verification

## Intent

Preserve interrupted or failed cook implementation exactly enough to resume it: remote restart recovery must retain the exact session/branch/head identity and merge only the pinned `origin/<branch>` head; force-kill cancellation must retain remote delivery identity even when terminal sync metadata is absent; every cancellation path must use the same preserve-then-kill invariant; structured secrets must not leak through merge diagnostics; and dirty-worktree preservation must be visible in production quiet mode. The review target is draft PR #7, `recovery/infra-preserve-unmerged-cook-branches`, reviewed at the new remote head `07037a918e8b6d73799abf401971a3228d5c9243`. The prior reviewed head was `7a9318c5515c1615cc142623b08a3aaa1af3a7dc`, so the implementation stage did push a new commit (`07037a9 fix(loop): preserve recovery identity through failure paths`). This review does not implement, merge, close, mark ready, or otherwise mutate the PR.

## Verdict: REJECT

The new commit materially fixes the happy paths for all five prior blockers, and the required suites pass. Direct adversarial probes still reproduce recovery-preservation failures in the cancellation boundary: the post-kill finalizer can overwrite a good pre-kill baseline with a degraded record and erase the exact remote head, and spawn-metadata read/parse failures silently downgrade a remote cancellation to local preservation. Those are not edge-case polish issues in this PR; they are the same class of rare terminal-sync/crash race the branch exists to close. PR #7 should remain draft and unmerged until cancellation preservation is monotonic and fail-closed.

Cross-model reviewer note: the adversarial-review skill requires reviewers to run through the opposite model CLI (`codex exec` or `claude -p`). Neither executable is installed or on PATH (`where.exe codex` and `where.exe claude` also found nothing), so no external reviewer output files could be produced in `/tmp/adversarial-review.U4atB6`. I did not substitute same-model subagents and I do not claim panel consensus. The findings below are direct Skeptic/Architect/Minimalist-style inspection plus executable probes.

## Verification performed

At reviewed head `07037a918e8b6d73799abf401971a3228d5c9243`, in the tracked implementation worktree:

- `go test ./loop ./worktree -count=1` — passed (`ok github.com/poteto/noodle/loop` in 283.611s, `ok github.com/poteto/noodle/worktree` in 41.402s).
- `go vet ./loop ./worktree` — passed.
- Focused loop regressions — passed in 20.843s:
  - `TestUnpinnedRemoteMergeFailurePreservesIdentityThroughArchival`
  - `TestUnpinnedRemoteCompletionFailsBeforeMergingAndPreservesBranch`
  - `TestControlStopKillPreservesDispatchKnownRemoteBranchBeforeTerminalSync`
  - `TestControlStopAllWritesCancellationPreservation`
  - `TestRequeuedRemoteMergeRetainsRemoteIdentity`
  - `TestIsBranchMergedChecksRemoteTrackingRef`
  - `TestMergeCookWorktreeEmitsStructuredCleanupWarnings`
- Focused worktree regressions — passed in 9.059s:
  - `TestCommandErrorRedactsCredentialsAndSecrets`
  - `TestMergeWithDirtyWorktree`
  - `TestMergeDirtyRootGuardPreservesBranch`
  - `TestMergeRemoteBranchRejectsUnexpectedHead`
  - `TestMergeRemoteBranchRefreshesRemoteHeadBeforeMerging`
  - `TestMergeStashPopConflictStopsBeforeRootMerge`
- `git diff --check origin/main...HEAD` — passed.
- `git diff --check 7a9318c5515c1615cc142623b08a3aaa1af3a7dc..07037a918e8b6d73799abf401971a3228d5c9243` — passed.
- Temporary adversarial probe tests were added only for execution and deleted afterward. Three probes intentionally failed as evidence and one production-shaped probe passed; no probe file remains.

A first archive-copy test run was not used as evidence because copying the PR outside git made fixture input hashing omit ignored `.noodle` fixture files. The authoritative suite above ran in the tracked implementation worktree at the exact PR head and left that worktree clean.

## Prior-blocker verification

1. **Unpinned remote merge failure / archival:** fixed on the production-shaped path. `TestUnpinnedRemoteMergeFailurePreservesIdentityThroughArchival` passed. `failMergingStage` now translates the merge recovery node into `worktree_preservation` before the reducer clears `stage.Merge`, includes merge identity in failure events, queues scheduler recovery, and `reconcileFailedOrders` retains failed orders with preservation metadata instead of deleting the only canonical handle.
2. **Force-kill cancellation before terminal sync:** partially fixed. Dispatch-time delivery metadata exists, and the committed `controlStopKill` regression passed. However Findings 1-3 show the invariant is still not monotonic, fail-closed, or applied to every force-kill cancellation path.
3. **`stop-all` bypass:** fixed for the specifically reported path. `controlStopAll` now snapshots active cooks and routes each through `forceKillCookWithPreservation`; the focused regression passed.
4. **Escaped embedded JSON redaction:** partially fixed. Flat JSON, YAML-like spellings, bearer authorization, camelCase, and one-level escaped JSON were redacted in the probe and committed tests passed. Doubly escaped embedded JSON still leaks (Finding 4).
5. **Dirty-worktree visibility in production quiet mode:** fixed for local merges. A real-git probe using `worktree.App{Quiet: true}` left `dirty.txt` in place and wrote the warnings (`preserved dirty worktree ...` and `failed to delete branch ...`) to both loop logs and durable `loop-events.ndjson` despite suppressed terminal output.

## Findings

1. **high — cancellation finalization is not monotonic and can erase the exact remote head captured before the kill.**
   - Lens: Skeptic
   - Principle: fix-root-causes, prove-it-works, serialize-shared-state-mutations
   - References at reviewed head: `noodle/loop/control.go:369-377` writes a baseline, force-kills, then finalizes; `noodle/loop/worktree_preservation.go:140-177` rebuilds `cook.preservation` from scratch and overwrites the baseline; `noodle/loop/worktree_preservation.go:47-52` re-resolves `RemoteHead` on every rebuild.
   - Executable probe: `TestPR7ProbeCancellationFinalizerDoesNotEraseBaselineRemoteHead` arranged a dispatch-time delivery branch whose head was resolvable before the kill, then made that remote ref unavailable during `ForceKill`. The test failed as evidence: final metadata kept `RemoteBranch: "noodle/cloud-session"` but had `RemoteHead: ""` instead of the pre-kill baseline head `95b18f0b8b6c45674b75171a5cbd79a627fa4150`.
   - Impact: the implementation successfully writes the stronger pre-kill record and then destroys part of it in the weaker post-kill record. If the remote branch is force-pushed, rebased, deleted, or simply unreachable after cancellation, the exact commit identity may be the only immutable recovery handle. Branch-name preservation alone does not satisfy exact recovery under the race this PR targets.
   - Recommendation: make cancellation metadata additive/monotonic. Carry the baseline forward into finalization and never replace a non-empty branch/head/session/worktree value with an empty or less precise post-kill value. Refresh dirty/checkpoint state separately from immutable identity. Add a regression that changes remote availability or the remote ref inside `ForceKill` and asserts the baseline head survives.

2. **high — spawn-metadata failures fail open and silently misclassify remote cancellation as local.**
   - Lens: Skeptic
   - Principle: boundary-discipline, fix-root-causes, prove-it-works
   - References: `noodle/loop/worktree_preservation.go:22-31` only uses dispatch delivery when both `readSessionSyncResult` and `readSessionDeliveryResult` return nil error; `noodle/loop/cook_merge.go:214-239` correctly defines read/parse errors for delivery metadata, but callers discard those errors in this path. Local branch/worktree fallback then proceeds as though the cook were local.
   - Executable probe: `TestPR7ProbeCorruptSpawnMetadataFailsOpenToLocalCancellation` corrupted `spawn.json` before `controlStopKill`. The operation returned nil error and wrote `Mode: "local"`, `RemoteBranch: ""`, `RemoteHead: ""` for a Devin remote cook. The test failed as evidence.
   - Impact: one unreadable or malformed metadata file converts a remote cancellation into a local-looking preservation record while still killing the session. This is fail-open boundary behavior in the exact metadata layer used to prevent recovery-handle loss. Even if atomic writes make partial files unlikely, permission errors, disk corruption, older/incomplete metadata, and hand repair are all boundary realities; silent downgrade is not acceptable in a fail-closed recovery system.
   - Recommendation: propagate sync/delivery metadata read and parse errors into cancellation preservation before killing. If identity cannot be determined, refuse the force-kill or explicitly preserve a tombstone containing the error and all ordinary attempt/session identity. Do not silently fall back to `local`. Consider using runtime-native metadata such as Devin `sync_branch` as a secondary identity source when spawn delivery is absent, but not as a reason to swallow corruption.

3. **medium — several force-kill cancellation paths still bypass the preserve-then-kill pipeline.**
   - Lens: Architect
   - Principle: foundational-thinking, serialize-shared-state-mutations, fix-root-causes
   - References: `controlStopKill`, supersession, and stop-all now use `forceKillCookWithPreservation` (`noodle/loop/control.go:357-385`, `noodle/loop/loop_cycle_pipeline.go`), but `killCook` still directly returns `cook.session.ForceKill()` at `noodle/loop/cook_steer.go:16-24`; non-steerable steer-respawn force-kills and detaches at `noodle/loop/cook_steer.go:151-181` without a baseline; shutdown leaked-session cleanup force-kills directly at `noodle/loop/loop.go:633-646`; `controlAdvance` also force-kills directly in `noodle/loop/control_scheduler.go`.
   - Executable probe: `TestPR7ProbeControlKillWritesPreKillBaseline` called the production `controlKill` path for a remote cook with dispatch delivery metadata. It failed as evidence: immediately after the kill, stage `Extra` was `nil`; no durable cancellation baseline existed before watcher completion.
   - Impact: a normal watcher completion may often mask the direct-kill gap by finalizing later, but that is the same race-shaped reliance the PR is trying to remove. A crash or shutdown between kill and watcher finalization has no pre-kill baseline. Steer-respawn is especially risky for non-steerable remote runtimes because the respawn prompt is built from local session transcript context, not durable remote delivery identity.
   - Recommendation: route every intentional force-kill/detach operation through one shared cancellation pipeline, or explicitly document and test which operations are not cancellations. `kill`, `steerRespawn`, shutdown emergency cleanup, and advance should not each invent separate semantics. If emergency shutdown cannot block on metadata, still write the best-effort baseline before the kill and surface degradation.

4. **medium — doubly escaped embedded JSON secrets still leak.**
   - Lens: Skeptic
   - Principle: boundary-discipline, prove-it-works
   - References: redaction is regex-only in `noodle/worktree/merge_failure.go:66-80`; `escapedKeySecretPattern` at line 71 recognizes exactly one backslash before escaped quotes.
   - Executable probe: `TestPR7ProbeRedactsEscapedEmbeddedJSONMatrix` failed as evidence. One-level escaped values were redacted, but output shaped as `{\\\"access_token\\\":\\\"double-escaped-secret\\\"}` retained `double-escaped-secret`. Flat JSON, YAML-like spelling, bearer authorization, and one-level escaped access/refresh/GitHub token forms were redacted in the same probe, so existing forms did not regress.
   - Impact: nested JSON inside another serialized error is realistic when a tool response is embedded in an outer failure envelope. Command output becomes durable merge failure and scheduler text, so this is still a secret-boundary leak, albeit narrower than the original one-level escaped JSON blocker.
   - Recommendation: normalize nested escape layers before redaction or apply escaped-key redaction iteratively for multiple backslash depths. Keep a matrix covering flat JSON, YAML, camelCase/snake_case, URL credentials, bearer/authorization, one-level escaped JSON, doubly escaped JSON, and non-secret diagnostic preservation.

## Regression inspection

- **Dirty-root protection:** no regression found. `TestMergeDirtyRootGuardPreservesBranch` and the full worktree suite passed; the dirty-root guard still runs before mutation and produces typed recovery metadata.
- **Cancellation checkpoints:** checkpoint capture itself was not regressively broken in the passing suite, but Findings 1-3 mean the surrounding identity pipeline is still not durable under the races that matter.
- **Retry behavior:** no direct regression found in the full loop suite. Existing preservation-aware retry tests passed. I did not find evidence that preserved metadata is reset or discarded on retry.
- **Merge locking:** no regression found. Local and remote merge paths still acquire the same merge lock before mutation.
- **Branch preservation:** local dirty-worktree preservation improved and was proven with real git in quiet mode. Remote cleanup warnings remain less structured than local warnings, but merged remote content is already in the integration branch, so I did not rate that as a blocker.
- **`origin/<branch>` ancestry:** no regression found. `TestIsBranchMergedChecksRemoteTrackingRef` passed, and exact remote heads are checked as commit IDs before ancestry decisions.
- **Fail-closed semantics:** still deficient in the cancellation metadata boundary because metadata errors are swallowed and downgraded to local preservation (Finding 2). Remote merge itself remains fail-closed when no exact head is available.

## What went well

- The implementation stage did push new work; this was not a stale-head review.
- Unpinned remote completion no longer enters `merging` without an exact head, and the committed production-shaped archival regression passed.
- Dispatch-time delivery metadata is the right architectural direction: remote branch identity is now available before terminal synchronization rather than being reconstructed too late.
- `stop-all` now uses the same preservation pipeline as the single-stop force-kill path.
- Dirty local worktree preservation is no longer invisible in production quiet mode: structured warnings reached durable loop events in the real-git probe.
- Exact-head remote merge validation, dirty-root protection, stash-pop failure handling, merge locking, and remote-tracking ancestry all passed focused or full-suite verification.

## Lead judgment

1. **Accept as high.** The probe does not merely show absence of a head in a bad environment; it shows the implementation erasing a head that it had already captured in the baseline. For a recovery-preservation PR, non-monotonic metadata is a ship blocker.
2. **Accept as high.** The probe demonstrates silent downgrade rather than a noisy boundary error. Even if malformed metadata is uncommon, recovery code exists for abnormal states and must fail closed.
3. **Accept as medium.** The watcher may often repair direct `kill` afterward, so this is not proven permanent loss in the normal path. It is still an incomplete application of the PR's central invariant and preserves a crash window.
4. **Accept as medium.** The double-escaped shape is narrower than the original escaped-JSON blocker, but it is a realistic nested diagnostic and a secret leak. It should be fixed before treating redaction as complete.

I reject the potential objection that these are only style or theoretical issues: each high/medium finding is tied either to executable evidence or to a concrete bypass in the same cancellation boundary. I also reject any implication of cross-model panel consensus; none exists because both required CLIs are unavailable. The direct evidence is nevertheless sufficient to keep PR #7 draft and unmerged.
