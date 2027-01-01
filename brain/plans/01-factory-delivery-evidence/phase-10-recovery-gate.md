# Phase 10: Enforce the gate in recovery, reconciliation, and cleanup

Back to [[plans/01-factory-delivery-evidence/overview]]

## Goal

Preserve merge facts, locators, negative evidence, and migration ownership across crashes, restarts, adopted sessions, worktree cleanup, branch pruning, and garbage collection without authorizing invalid completion.

## Changes

- `noodle/loop/reconcile.go`: reconcile canonical `merging` and `merged` stages using persisted locators and integration refs. For old `merging` stages first determine whether the merge physically landed; emit `merge_failed` or capture/prove and emit `merge_completed`, but never completion-authorize without the shared post-merge validation path. Revalidate migration-pending orders and resolver-unverified merged stages with fresh snapshots.
- `noodle/worktree` cleanup/prune helpers: use merged/containment-aware preservation checks, retain `refs/noodle/factory-evidence/`, distinguish merged record lineage from unrelated duplicate branch names, and never delete the only committed negative-evidence copy.
- `noodle/loop` focused recovery tests: temporary repositories cover crash before/after ingest `stage_completed`, during/after physical merge before ingest `merge_completed`, after `merge_completed` before validation, after denial/park/authorization/close-incomplete, restart, adopted writer migration, resolver outage, branch deletion, worktree pruning, patch-equivalent cleanup, and ambiguous locators.

## Data structures

- `RecoveredMergeState`: no merge landed, merge landed but not yet canonical, canonical merged awaiting validation, merge failed, or ambiguous.
- `RecoveredRecord`: locator, preserved record bytes, branch/sync/mainline lineage, containment proof, and negative-evidence preservation ref.
- `RecoveryDecision`: revalidate, authorize, park for repair/control, fail/requeue merge, preserve and close incomplete, or remain blocked for migration/resolver availability.

## Routing

Use Claude with `claude-opus-4-6`; invoke `go-best-practices` and `testing`.

## Verification

- Static: focused recovery/cleanup tests, full test suite, and vet pass.
- Runtime: prove every row in the overview crash matrix. Restarted loops must use canonical facts rather than infer completion from physical git state. A landed merge is preserved as a fact but cannot be authorized until evidence validation passes.
- Prove missing pre-merge lineage can trigger reconstruction/requeue or non-completion control but never completion; a deleted branch after a proven merge is not fatal; ambiguous lineage fails closed; migration crash recovery is idempotent; and cleanup/GC never erases the only blocked/rejected evidence.
