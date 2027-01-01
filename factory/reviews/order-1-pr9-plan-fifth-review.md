# Adversarial review: order-1 PR #9 fifth factory-delivery-evidence plan revision

- Review date: 2027-01-01
- Review target: draft PR #9, branch `recovery/order-1-factory-delivery-evidence-plan`, head `9f6a0b4733e6b1a83aa6aacf0972cf9b55959b10`
- Revision reviewed: fifth-revision commit `9f6a0b4733e6b1a83aa6aacf0972cf9b55959b10` and its full plan tree; compared with fourth-review head `823f4735281e3e61a4f1841bc67d4fa4be26036a`
- Prior review: `factory/reviews/order-1-pr9-plan-fourth-review.md` from `recovery/order-1-pr9-plan-fourth-review-2027-01-01` at `00ae0a32de7c6a762d360b38ca6d6fcc8c5526f4`
- Review mode: non-merging adversarial plan review. No implementation performed and no PR state changed.
- Scope: `brain/plans/01-factory-delivery-evidence/overview.md` and its phase files at the reviewed head; review focused on the fourth-review blockers and follow-ups.

## Reviewer execution note

The supplied adversarial-review methodology requires opposite-model reviewers to run through `codex exec` or `claude -p`. Neither `codex` nor `claude` is installed in this environment; command lookup returned no executable for either. `opencode` is present, but I did not substitute it because that would violate the supplied methodology's hard constraint. No independent reviewer outputs were produced, and no panel consensus is claimed. The verdict below is my direct review of the plan diff and current target files.

The current PR head was checked through GitHub CLI and fetched from `origin`. Both report `9f6a0b4733e6b1a83aa6aacf0972cf9b55959b10`; no newer head was present at review time. The reviewed commit changes only plan documentation. `git diff --check 823f4735281e3e61a4f1841bc67d4fa4be26036a..9f6a0b4733e6b1a83aa6aacf0972cf9b55959b10` passed.

## Intent

Make the existing factory-delivery-evidence plan implementation-ready by closing the three fourth-review lifecycle/migration blockers and assigning the medium follow-ups concrete design ownership and verification, without broadening the evidence schema or implementing production behavior.

## Verdict: PASS

The fifth revision closes all three fourth-review high-severity blockers in the canonical state machine and migration contract. Each listed medium follow-up now has an owner and explicit tests. I found no new material plan-level blocker in the reviewed delta.

## Findings

None.

## Fourth-review blocker closure

1. **Legacy snapshot identity upgrade before writer-exit reconciliation: closed.** The plan now makes identity/schema upgrade the first canonical mutation for old snapshots, remaps stage, attempt, review, merge-recovery, retry, locator, and replacement-history references atomically, and persists the upgrade before projection regeneration or writer-liveness reconciliation. An unsupported or ambiguous snapshot remains untouched and blocks identity-dependent recovery and dispatch. The startup sequence and crash cases explicitly prohibit `stage_writer_exited` before this barrier. Evidence: `overview.md:140,215,446-450`; `phase-02-immutable-identity.md:12,29-32`; `phase-14-recovery-gate.md:11,28-30`.

2. **Post-merge parked approval: closed.** The plan preserves lifecycle `merged` and the landed merge fact while a pending-review overlay blocks dispatch. After fresh validation, post-merge approval emits `stage_review_approved` followed directly by `stage_completion_authorized`; the reducer requires the retained merge fact and `post_merge_authorization` resume action. The event table and crash matrix forbid `stage_completed`, re-entering `merging`, or another merge on this path. Evidence: `overview.md:197-202,214,421-428,458-460`; `phase-05-canonical-completion.md:13,32`; `phase-13-control-path-gate.md:12,29`.

3. **Migration resolution of pending review on a retired attempt: closed.** One `factory_delivery_migration_updated` transition atomically applies topology reset/insertion and archives a pending-review node targeting a retired attempt as `superseded_by_migration`, retains locator and negative-evidence references, invalidates prior approval, and removes the dispatch blocker. The reducer rejects retirement that leaves an active review on the old identity. An unchanged attempt may keep its review only if its exact identity remains valid. Evidence: `overview.md:379-391`; `phase-11-migration-backfill.md:13,21,30-31`; `phase-14-recovery-gate.md:13,30`.

## Medium follow-ups

- **Dispatch capacity semantics: addressed.** Phase 05 separates per-order eligibility from global execution capacity. Writer-exited, merged, active-review, migration, and evidence-retry states block that order but do not consume worker capacity; launch reservations and live/adopted writers do. Tests cover both predicates and resolver backoff. Evidence: `phase-05-canonical-completion.md:12-14,33`; `phase-14-recovery-gate.md:13,30`.
- **Dispatch-time routing mutation ownership: addressed.** Phase 02 persists resolved provider/model/inheritance/role/config revision in executor-owned `dispatch_requested` before process launch; phase 00 inventories routing assignment as a canonical writer. Verification requires durable reservation before spawn and retained assignment history after failed launch. Evidence: `phase-00-mutation-executor.md:13`; `phase-02-immutable-identity.md:13,21,35`.
- **Scheduler amendment correlation round-trip: addressed.** Phase 03 assigns the scheduler skill, prompt, schema examples, and repair prompt the required retained-stage/topology correlation contract, and tests round-trip preservation plus rejection of omitted or changed keys. Evidence: `phase-03-topology-authority.md:13,21,32`.
- **Rollout compatibility with enforcement off: addressed.** The single typed config is loop-startup owned and disabled by default in production. Diagnostics remain non-blocking; merges still record `merge_completed` then `stage_completion_authorized`, while non-mergeable stages retain the legacy successful completion path. The plan forbids a second completion route and tests flag-off behavior. Evidence: `overview.md:219`; `phase-15-rollout-end-to-end.md:12,30`.
- **Leading-stage classification: addressed.** Factory shape is detected anywhere in topology. Only explicitly classified recovery or scheduler-decision preludes may precede a unique implementation stage; unsupported or contradictory leading topology fails closed. Admission rules and tests cover those cases. Evidence: `overview.md:163-187`; `phase-04-admission-classification.md:11,29-30`.
- **Failed-migration recovery: addressed.** `retry-migration` is an actor/reason and topology-version guarded control transition. It revalidates durable inputs and preservation refs, retains failed-generation history, reuses a plan ID only for unchanged payload, and cannot unblock dispatch before migration completes. Failure/retry/restart tests are assigned. Evidence: `overview.md:368-382`; `phase-11-migration-backfill.md:14,20,33`; `phase-13-control-path-gate.md:11,19`; `phase-14-recovery-gate.md:13,30`.

## Preserved decisions and strengths

- The merge fact remains distinct from completion authorization. `merge_completed` leaves canonical status `merged`; only `stage_completion_authorized` completes a mergeable stage. Evidence: `overview.md:191-200`.
- The blocked schema remains honest: branch, PR URL, and target head are conditional on objects that actually exist; nulls, empty strings, and sentinels remain invalid. Evidence: `overview.md:50-63`.
- Immutable stage and attempt identity, canonical-authoritative topology, executor-owned durable mutation, minimized versioned locator references, and schema-v1 evidence ownership remain intact. Evidence: `overview.md:103-126,134-145,318-320`.
- Migration still supplies validated durable inputs and topology only. Evidence-owning repair/retry stages make any delivery-record commit; migration has no direct delivery-record write path. Evidence: `overview.md:384,403`; `phase-11-migration-backfill.md:14,32-33`.
- The startup barrier, approval event sequences, migration disposition, capacity rules, routing assignment, and scheduler correlation are paired with specific failure/restart or ordered-event tests rather than prose-only requirements.

## What went well

- The identity-upgrade barrier makes the formerly impossible writer-exited state explicit and recoverable without positional event identities.
- Post-merge approval now follows a distinct, reducer-guarded transition from the pre-merge approval path.
- Migration resolves review state in the same canonical transition as attempt retirement, so redispatch cannot remain blocked by a stale review node.
- The six medium follow-ups each name code/design ownership and test obligations without changing the accepted scope.

## Lead judgment

The three prior high-severity findings are closed by explicit state transitions, barriers, and atomic migration behavior. All six medium follow-ups are assigned concrete owners and tests. No material finding remains, so the plan passes this review. Because the required opposite-model CLIs were unavailable, this is not reviewer consensus; implementers still need to prove the planned behavior against runtime code and tests when implementation begins.

No implementation, merge, close, ready-state change, auto-merge action, issue mutation, or project-item mutation was performed.
