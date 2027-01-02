# Phase 14: Build recovery, reconciliation, and cleanup enforcement

Back to [[plans/01-factory-delivery-evidence/overview]]

## Goal

Preserve writer-exit facts, merge facts, locators, retry state, negative evidence, and migration ownership across crashes, restarts, adopted sessions, worktree cleanup, branch pruning, and garbage collection without authorizing invalid completion.

## Changes

- `noodle/loop/reconcile.go`, `noodle/loop/schedule_recovery.go`, and `noodle/loop/canonical_checkpoint.go`: move stale-dispatch, schedule-recovery, cleanup, reconciliation, and failure-metadata canonical writes through the mutation executor. Enforce startup order: load snapshot, durably upgrade legacy identities, regenerate projection, reconcile writer liveness, due evidence retries, stale dispatches, migration, merge recovery, then admission/dispatch. If identity upgrade fails, do not emit `stage_writer_exited` or run downstream recovery. Reset only never-started or failed-launch stale dispatches, and reconcile canonical `merging`/`merged` stages using persisted locators, pre/post integration heads, and structured merge evidence.
- `noodle/worktree` cleanup/prune helpers: use merged/containment-aware preservation checks, retain `refs/noodle/factory-evidence/`, distinguish merged record lineage from unrelated duplicate branch names, and never delete the only committed negative-evidence copy.
- `noodle/loop` focused recovery tests: temporary repositories cover every overview crash row, legacy snapshot identity-upgrade crashes, restart, adopted writer migration, writer-exit transition, resolver outage/backoff, branch deletion, worktree pruning, patch-equivalent cleanup, physical-merge ambiguity, pre/post-merge approved pending-review restart, migration review-node resolution, downstream order blocking versus capacity, failed-migration retry, and ambiguous locators.

## Data structures

- `RecoveredWriterState`: live/adopted writer, never-started stale dispatch, processless post-exit writer, or ambiguous liveness requiring fail-closed control.
- `RecoveredMergeState`: no merge landed, merge landed but not yet canonical, canonical merged awaiting validation, merge failed, or ambiguous.
- `RecoveredRecord`: locator reference, preserved record bytes, branch/sync/mainline lineage, containment proof, and negative-evidence preservation ref.
- `RecoveryDecision`: revalidate, authorize, schedule evidence retry, park for repair/control, fail/requeue merge, preserve and close incomplete, or remain blocked for migration/resolver availability.

## Routing

Use Claude with `claude-opus-4-6`; invoke `go-best-practices` and `testing`.

## Verification

- Static: focused recovery/cleanup tests, full test suite, and vet pass.
- Runtime: prove every row in the overview crash matrix. A legacy snapshot upgrade persists before projection and writer-liveness reconciliation; failure leaves it untouched and blocks identity-dependent work. Restarted loops use canonical snapshot facts rather than infer completion from physical Git or process state. A processless post-exit writer becomes `writer_exited` exactly once; stale-dispatch reset never clears `writer_exited`, `merged`, active review, or durable retry state. A landed merge is preserved as a fact but cannot be authorized until evidence validation passes.
- Prove post-merge review recovery authorizes from the retained merge fact without a second `stage_completed` or merge; migration crash recovery preserves pending-review disposition and remains idempotent; a failed migration can retry only after revalidation; evidence retry survives restart without hot-looping; order-blocking states do not consume global capacity; cleanup/GC never erases the only blocked/rejected evidence. Structural identity/writer-exit/merge reconciliation remains active with enforcement off; only recovery evidence-policy enforcement waits for phase 15.
