# Phase 6: Close merge and restart recovery bypasses

Back to [[plans/01-factory-delivery-evidence/overview]]

## Goal

Ensure merge-queue completion and crash reconciliation cannot advance a factory order based on stale or absent evidence.

## Changes

- `noodle/loop/merge_cycle.go`: apply the shared decision before completing a queued merge result.
- `noodle/loop/reconcile.go`: revalidate the committed record before replaying completion for an already-merged or requeued stage.
- `noodle/loop/loop_merge_reconcile_test.go`: cover queue completion, restart replay, and missing/stale records.

## Data structures

- Reuse `GateResult` and the committed-record reader from phase 4. Recovery does not infer evidence from merge events or prior sessions.

## Routing

Use Codex with `gpt-5.4`; invoke `go-best-practices` and `testing`.

## Verification

- Static: focused merge/reconcile tests and vet pass.
- Runtime: simulate a completed merge with valid evidence and an interrupted/legacy merge with missing evidence. Only the valid case may emit stage/order completion or backlog `done`.
- Verify repeated reconciliation is idempotent and returns the same diagnostic until the record is repaired.
