# Phase 9: Close merge and restart recovery bypasses

Back to [[plans/01-factory-delivery-evidence/overview]]

## Goal

Ensure merge-queue completion and crash reconciliation cannot advance a factory order based on stale, unavailable, or absent evidence, while preserving merges that already completed.

## Changes

- `noodle/loop/merge_cycle.go`: re-resolve the locator and external snapshot, then apply the shared decision before completing a queued merge result or calling advancement.
- `noodle/loop/reconcile.go`: revalidate the committed record before replaying completion for an already-merged or requeued stage. Use the phase-5 locator for branch-present, branch-missing, remote-sync, and control-advance recovery states.
- `noodle/loop/loop_merge_reconcile_test.go`: cover queue completion, restart replay, already-merged branch-present, already-merged branch-missing, missing/stale records, resolver unavailability, ambiguous locator, and repeated reconciliation.

## Data structures

- Reuse `GateResult`, `RecordLocator`, and the committed-record reader from phases 5 and 7. Recovery does not infer evidence from merge events or prior sessions.
- Recovery outcome: `advance`, `park_for_repair`, `unverified_retry`, or `non_completion_control_required`; an already-landed merge is never rolled back by this gate.

## Routing

Use Codex with `gpt-5.4`; invoke `go-best-practices` and `testing`.

## Verification

- Static: focused merge/reconcile tests and vet pass.
- Runtime: simulate a completed merge with valid evidence and an interrupted/legacy merge with missing evidence. Only the valid case may emit loop `stage.completed`, loop `order.completed`, or backlog `done`; the already-created merge itself remains intact either way.
- Verify remote-sync and control-advance-after-kill fixtures resolve through their preserved locators, deleted pre-merge branches fail closed, repeated reconciliation is idempotent, and the same diagnostic returns until the record is repaired.
