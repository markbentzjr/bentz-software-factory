# Phase 11: Migrate active legacy factory orders without direct evidence writes

Back to [[plans/01-factory-delivery-evidence/overview]]

## Goal

Provide the executable owner that migrates active legacy factory orders after schema-v1 writer instructions exist, without deadlocking at writer exit, racing writers, fabricating evidence, or writing delivery records directly.

## Changes

- `noodle/factorydelivery/migration.go` and migration tests: define durable backfill input validation and the pure migration planner for active legacy orders at `factory-issue`, `quality`, and `reflect`. Deny transcript, `stage_message`, ephemeral-event, shell-cache, and unsupported-claim sources.
- `noodle/loop/factory_delivery_migration.go`: implement the runtime migration reconciler and versioned canonical migration-node state. Run it after writer-liveness reconciliation and before completion/redispatch of migration-pending orders; when a writer exits, require the durable `stage_writer_exited` fact and capture any committed locator before migration mutation. All durable transitions go through the mutation executor.
- `noodle/internal/reducer/reducer.go` and dispatch/reconcile tests: apply `factory_delivery_migration_updated` atomically with expected topology version and pre-minted stage IDs, preserve merge facts/locators, block dispatch with `factory_delivery_migration`, preserve completed history, reset only unfinished writer-exited attempts, supply schema-v1 instructions to reset/inserted attempts, and regenerate projection from canonical topology.

## Data structures

- `BackfillInput`: order, source record path/commit, source PR/revision metadata, migrated fields, durable evidence references, actor/control path, reason, and timestamp.
- `MigrationPlan`: no-op, writer-upgrade, writer-exited reset, implementation-repair insertion, quality-retry insertion, non-destructive merged-stage classification/insertion, or failed migration with typed issues.
- `MigrationRuntimeState`: schema version, pending/applying/completed/failed state, deterministic plan ID, actor/reason, timestamps, locator references/preservation metadata, expected topology version, typed issues, and crash-recovery metadata.

## Routing

Use Claude with `claude-opus-4-6` for runtime ownership/serialization review and Codex with `gpt-5.4` for implementation; invoke `go-best-practices` and `testing`.

## Verification

- Static: migration package, reducer, focused control/reconcile/dispatch tests, and vet pass.
- Runtime: build temporary orders at `factory-issue`, `quality`, and `reflect`. Prove never-started stages are upgraded in place, active/adopted writers block migration, process exit first becomes canonical `writer_exited`, that state allows migration without completion deadlock, exited in-flight attempts are migration-cancelled and reset with schema-v1 instructions, completed implementation evidence is repaired before quality, and reflect orders receive quality retry before reflection.
- Prove completed historical records are untouched, durable backfill input is preserved in stage metadata and later produces migration provenance, transcript backfill is denied, legacy blocked/reject evidence is preserved, completed stage/history entries are not rewritten, post-startup admissions are scanned, merged facts are never reset or hidden, completion cannot advance before migration, and crash recovery is idempotent without duplicate stage IDs.
