# Phase 14: Enforce the gate in recovery, reconciliation, and cleanup

Back to [[plans/01-factory-delivery-evidence/overview]]

## Goal

Preserve merge facts, locators, retry state, negative evidence, and migration ownership across crashes, restarts, adopted sessions, worktree cleanup, branch pruning, and garbage collection without authorizing invalid completion.

## Changes

- `noodle/loop/reconcile.go`: reconcile canonical `merging` and `merged` stages using persisted locators, pre/post integration heads, and structured merge evidence. Revalidate migration-pending orders and due evidence retry nodes with fresh snapshots.
- `noodle/worktree` cleanup/prune helpers: use merged/containment-aware preservation checks, retain `refs/noodle/factory-evidence/`, distinguish merged record lineage from unrelated duplicate branch names, and never delete the only committed negative-evidence copy.
- `noodle/loop` focused recovery tests: temporary repositories cover every overview crash row, restart, adopted writer migration, resolver outage/backoff, branch deletion, worktree pruning, patch-equivalent cleanup, physical-merge ambiguity, approved pending-review restart, and ambiguous locators.

## Data structures

- `RecoveredMergeState`: no merge landed, merge landed but not yet canonical, canonical merged awaiting validation, merge failed, or ambiguous.
- `RecoveredRecord`: locator reference, preserved record bytes, branch/sync/mainline lineage, containment proof, and negative-evidence preservation ref.
- `RecoveryDecision`: revalidate, authorize, schedule evidence retry, park for repair/control, fail/requeue merge, preserve and close incomplete, or remain blocked for migration/resolver availability.

## Routing

Use Claude with `claude-opus-4-6`; invoke `go-best-practices` and `testing`.

## Verification

- Static: focused recovery/cleanup tests, full test suite, and vet pass.
- Runtime: prove every row in the overview crash matrix. Restarted loops use canonical snapshot facts rather than infer completion from physical Git state. A landed merge is preserved as a fact but cannot be authorized until evidence validation passes.
- Prove missing pre-merge lineage can trigger reconstruction/requeue or non-completion control but never completion, a deleted branch after a proven merge is not fatal, ambiguous lineage fails closed, migration crash recovery is idempotent, evidence retry survives restart without hot-looping, and cleanup/GC never erases the only blocked/rejected evidence.
