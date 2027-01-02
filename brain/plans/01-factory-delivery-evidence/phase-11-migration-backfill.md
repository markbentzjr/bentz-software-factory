# Phase 11: Migrate active legacy factory orders without direct evidence writes

Back to [[plans/01-factory-delivery-evidence/overview]]

## Goal

Provide the executable owner that migrates active legacy factory orders after schema-v1 writer instructions exist, without deadlocking at writer exit, racing writers, fabricating evidence, or writing delivery records directly.

## Changes

- `noodle/factorydelivery/migration.go` and migration tests: define durable backfill input validation and the pure migration planner for active legacy orders at `factory-issue`, `quality`, and `reflect`. Deny transcript, `stage_message`, ephemeral-event, shell-cache, and unsupported-claim sources.
- `noodle/loop/factory_delivery_migration.go`: implement the runtime migration reconciler and versioned canonical migration-node state. Run it only after the snapshot identity-upgrade barrier and writer-liveness reconciliation, and before completion/redispatch of migration-pending orders. When a writer exits, require durable `stage_writer_exited` and capture any committed locator before migration mutation. All durable transitions go through the mutation executor.
- `noodle/internal/reducer/reducer.go` and dispatch/reconcile tests: apply `factory_delivery_migration_updated` atomically with expected topology version and pre-minted stage IDs, preserve merge facts/locators, block dispatch with `factory_delivery_migration`, preserve completed history, reset only unfinished writer-exited attempts, supply schema-v1 instructions to reset/inserted attempts, and regenerate projection from canonical topology. If a reset retires an attempt targeted by an active pending-review node, the same event archives/resolves that node as `superseded_by_migration`, retains its locator and negative evidence, invalidates its approval, and removes its dispatch blocker. The reducer rejects any topology reset that leaves an active review attached to a retired attempt.
- `noodle/loop/factory_delivery_migration.go` and migration control tests: keep failed migration blocking until a `retry-migration` command validates the repaired durable inputs and preservation refs. Reuse the plan ID only for an unchanged canonical payload; otherwise retain the failed generation and create a deterministic new plan generation. Neither retry nor migration writes delivery-record content.

## Data structures

- `BackfillInput`: order, source record path/commit, source PR/revision metadata, migrated fields, durable evidence references, actor/control path, reason, and timestamp.
- `MigrationPlan`: no-op, writer-upgrade, writer-exited reset, implementation-repair insertion, quality-retry insertion, non-destructive merged-stage classification/insertion, or failed migration with typed issues.
- `MigrationRuntimeState`: schema version, pending/applying/completed/failed state, deterministic plan ID, run generation, transition ID, actor/reason, timestamps, locator references/preservation metadata, expected topology version, typed issues, failed-generation history, and crash-recovery metadata. Transition IDs are deterministic per plan/run/state transition, so retry can reuse an unchanged plan ID without colliding with the earlier applied failure mutation.
- `PendingReviewMigrationDisposition`: exact stage/attempt target, retained locator/preservation refs, prior approval invalidation, and terminal reason `superseded_by_migration`.

## Routing

Use Claude with `claude-opus-4-6` for runtime ownership/serialization review and Codex with `gpt-5.4` for implementation; invoke `go-best-practices` and `testing`.

## Verification

- Static: migration package, reducer, focused control/reconcile/dispatch tests, and vet pass.
- Runtime: build temporary orders at `factory-issue`, `quality`, and `reflect`, including processless quality and reflect pending-review parks. Prove never-started stages are upgraded in place, active/adopted writers block migration, process exit first becomes canonical `writer_exited`, that state allows migration without completion deadlock, exited in-flight attempts are migration-cancelled and reset with schema-v1 instructions, completed implementation evidence is repaired before quality, and reflect orders receive quality retry before reflection.
- Prove migration atomically archives each pending-review node targeting a reset quality/reflect attempt, retains locator/negative evidence, invalidates approved state, and permits redispatch after restart. Prove a review for an unchanged attempt remains active only when that exact identity is preserved.
- Prove completed historical records are untouched, durable backfill input is preserved in stage metadata and later produces migration provenance, transcript backfill is denied, legacy blocked/reject evidence is preserved, completed stage/history entries are not rewritten, post-startup admissions are scanned, merged facts are never reset or hidden, completion cannot advance before migration, and crash recovery is idempotent without duplicate stage IDs.
- Force a migration failure, repair its durable preconditions, and retry through the control path. Verify the order stays blocked until completion, unchanged inputs reuse the same plan ID, changed inputs create a new generation, and no migration path writes the delivery record.
