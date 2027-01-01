# Phase 7: Migrate active legacy orders before enforcement

Back to [[plans/01-factory-delivery-evidence/overview]]

## Goal

Provide the executable runtime owner, serialization, and exact migration/backfill mechanism for in-flight legacy factory orders before any enforcement phase can gate them. Migration orchestrates pipeline repair but never writes delivery-record content directly.

## Changes

- `noodle/factorydelivery/migration.go` and migration tests: define durable backfill input validation and the pure migration planner for active legacy orders at `factory-issue`, `quality`, and `reflect`. Deny transcript, `stage_message`, ephemeral-event, shell-cache, and unsupported-claim sources. Preserve blocked/rejected outcomes and never rewrite completed history.
- `noodle/loop/factory_delivery_migration.go`: implement the runtime migration reconciler, versioned canonical migration-node state, and ingest/reducer support for `factory_delivery_migration_updated`. Invoke it during startup reconciliation after canonical/pending/adopted/stale-dispatch state is known and before merge recovery or first dispatch; invoke the same owner before completion/redispatch of migration-pending orders. Manage pending/applying/completed/failed states in the serialized orders/canonical mutation path, capture locators and preservation refs, classify stages, validate durable inputs, reset exited in-flight attempts, insert exactly positioned repair/retry stages, and recover idempotently after crashes.
- `noodle/loop/model_routing.go`, `noodle/loop/reconcile.go`, and `noodle/loop/control_orders.go`: block dispatch with reason `factory_delivery_migration`, wire the startup/reconcile owner and implement the shared deterministic pipeline-mutation builder used by migration to insert implementation repair/rework or quality retry stages at the exact positions in the overview, store validated `BackfillInput` in stage `Extra`, and reset downstream unfinished stages only when required without mutating completed stage history. The public `repair-stage` command and its actor/reason validation remain phase 9 scope.

## Data structures

- `BackfillInput`: order, source record path/commit, source PR/revision metadata, migrated fields, durable evidence references, actor/control path, reason, and timestamp. A validated copy is stored in `Extra["factory_backfill_input"]` on the inserted repair/retry stage.
- `MigrationPlan`: no-op, writer-upgrade, in-flight reset, implementation-repair insertion, quality-retry insertion, or failed migration with typed issues.
- `MigrationRuntimeState`: schema version plus pending, applying, completed, or failed state; deterministic plan ID, actor/reason, timestamps, migration locator/preservation metadata, typed issues, and crash-recovery metadata.
- `MigrationResult`: classification/pipeline mutation result plus the original untouched historical state. Actual evidence backfill commits are produced later by the inserted evidence-owning stage, not by the migration reconciler.

## Routing

Use Claude with `claude-opus-4-6` for runtime ownership/serialization review and Codex with `gpt-5.4` for implementation; invoke `go-best-practices` and `testing`.

## Verification

- Static: migration package tests, focused control/reconcile/dispatch tests, and vet pass.
- Runtime: build temporary orders at `factory-issue`, `quality`, and `reflect`. Prove never-started stages are upgraded in place, exited in-flight attempts are migration-cancelled and reset with schema-v1 instructions, completed implementation evidence is repaired before quality, and reflect orders receive quality retry before reflection.
- Prove one completed historical record is untouched, durable backfill input is preserved in stage metadata and later produces migration provenance, transcript backfill is denied, legacy blocked/reject evidence is preserved, and completed stage/history entries are not rewritten.
- Prove migration/writer concurrency structurally: an active or adopted writer keeps migration pending, completion cannot advance before migration, dispatch is blocked, migration performs no record write or pipeline mutation while the writer owns the lineage, only the serialized loop reconciler can transition migration state, and an in-progress crash restarts idempotently without duplicate repair stages.
