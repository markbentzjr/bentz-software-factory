# Phase 14: Build recovery, reconciliation, and cleanup enforcement

Back to [[plans/01-factory-delivery-evidence/overview]]

## Goal

Preserve writer-exit facts, merge facts, locators, retry state, negative evidence, and migration ownership across crashes, restarts, adopted sessions, worktree cleanup, branch pruning, and garbage collection without authorizing invalid completion.

## Changes

- `noodle/loop/reconcile.go` and `noodle/loop/schedule_recovery.go`: move stale-dispatch, schedule-recovery, cleanup, reconciliation, and failure-metadata canonical writes through the mutation executor; reconcile writer process liveness before migration/completion, emit `stage_writer_exited` through the mutation executor for processless post-exit running stages, reset only never-started or failed-launch stale dispatches, reconcile due evidence retry nodes before stale-dispatch reset, and reconcile canonical `merging`/`merged` stages using persisted locators, pre/post integration heads, and structured merge evidence.
- `noodle/worktree` cleanup/prune helpers: use merged/containment-aware preservation checks, retain `refs/noodle/factory-evidence/`, distinguish merged record lineage from unrelated duplicate branch names, and never delete the only committed negative-evidence copy.
- `noodle/loop` focused recovery tests: temporary repositories cover every overview crash row, restart, adopted writer migration, writer-exit transition, resolver outage/backoff, branch deletion, worktree pruning, patch-equivalent cleanup, physical-merge ambiguity, approved pending-review restart, downstream dispatch blocking, and ambiguous locators.

## Data structures

- `RecoveredWriterState`: live/adopted writer, never-started stale dispatch, processless post-exit writer, or ambiguous liveness requiring fail-closed control.
- `RecoveredMergeState`: no merge landed, merge landed but not yet canonical, canonical merged awaiting validation, merge failed, or ambiguous.
- `RecoveredRecord`: locator reference, preserved record bytes, branch/sync/mainline lineage, containment proof, and negative-evidence preservation ref.
- `RecoveryDecision`: revalidate, authorize, schedule evidence retry, park for repair/control, fail/requeue merge, preserve and close incomplete, or remain blocked for migration/resolver availability.

## Routing

Use Claude with `claude-opus-4-6`; invoke `go-best-practices` and `testing`.

## Verification

- Static: focused recovery/cleanup tests, full test suite, and vet pass.
- Runtime: prove every row in the overview crash matrix. Restarted loops use canonical snapshot facts rather than infer completion from physical Git or process state. A processless post-exit writer becomes `writer_exited` exactly once; stale-dispatch reset never clears `writer_exited`, `merged`, or durable retry state. A landed merge is preserved as a fact but cannot be authorized until evidence validation passes.
- Prove missing pre-merge lineage can trigger reconstruction/requeue or non-completion control but never completion, a deleted branch after a proven merge is not fatal, ambiguous lineage fails closed, migration crash recovery is idempotent, evidence retry survives restart without hot-looping or downstream dispatch, cleanup/GC never erases the only blocked/rejected evidence, structural writer-exit/merge reconciliation remains active once implemented, and only recovery evidence-policy enforcement remains behind the shared disabled rollout flag until phase 15.
