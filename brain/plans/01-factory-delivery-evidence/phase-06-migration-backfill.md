# Phase 6: Migrate active legacy orders before enforcement

Back to [[plans/01-factory-delivery-evidence/overview]]

## Goal

Provide the exact migration/backfill mechanism for in-flight legacy factory orders before any enforcement phase can gate them.

## Changes

- `noodle/factorydelivery/migration.go`: define durable backfill input validation and the pure migration planner for active legacy orders at `factory-issue`, `quality`, and `reflect`. Deny transcript and `stage_message` sources.
- `noodle/factorydelivery/migration_test.go`: cover active legacy orders at each milestone, durable backfill success, missing durable evidence, transcript backfill denial, completed historical orders, and no rewrite of completed history.
- `noodle/loop/control_orders.go`: add the control operation that inserts implementation repair/rework or quality retry stages and resets downstream unfinished stages without mutating completed stage history.

## Data structures

- `BackfillInput`: order, source record path/commit, source PR/revision metadata, migrated fields, durable evidence references, actor/control path, reason, and timestamp.
- `MigrationPlan`: no-op, writer-upgrade, implementation-repair insertion, quality-retry insertion, or failed migration with typed issues.
- `MigrationResult`: durable record commit or repair-stage insertion result plus the original untouched historical state.

## Routing

Use Codex with `gpt-5.4`; invoke `go-best-practices` and `testing`.

## Verification

- Static: migration package tests and focused control tests pass.
- Runtime: build temporary orders at `factory-issue`, `quality`, and `reflect`. Prove the first remains in place for writer upgrade, the second receives implementation backfill or implementation repair before quality, and the third receives a pending quality retry before `reflect`.
- Prove one completed historical record is untouched, durable backfill can resume an active order, transcript backfill is denied, and completed stage/history entries are not rewritten.
