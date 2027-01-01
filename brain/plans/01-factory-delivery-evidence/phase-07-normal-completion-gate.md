# Phase 7: Gate normal stage completion

Back to [[plans/01-factory-delivery-evidence/overview]]

## Goal

Stop normal factory stage completion before worktree merge or advancement when the committed delivery record fails policy, while preserving explicit retry/rework paths for blocked and rejected outcomes.

## Changes

- `noodle/loop/cook_completion.go`: resolve the record locator and external snapshot, invoke shared policy before emitting the canonical merge-lifecycle completion event or merging, and revalidate in the common advancement function. Preserve worktrees for repair when validation fails. Normalize merge failures so canonical `merge_failed` precedes conflict parking or terminal failure.
- `noodle/event/loop_event.go`: add the loop audit event type `factory.delivery_gate_denied` with denial class and ordered issue payloads.
- `noodle/loop/cook_completion_factory_delivery_test.go`: add focused normal-completion tests using committed temporary worktrees for valid evidence, missing evidence, stale head, resolver unavailability, blocked implementation, rejected quality, blocked quality, and repaired records.

## Data structures

- `GateResult`: the phase-3 decision plus the record locator, resolution snapshot/failure, and ordered issues used for diagnostics.
- Validation failure ordering: loop `factory.delivery_gate_denied` before ingest `stage_review_parked`; successful queued ordering remains ingest `stage_completed` before ingest `merge_completed` before loop `stage.completed`.

## Routing

Use Codex with `gpt-5.4`; invoke `go-best-practices` and `testing`.

## Verification

- Static: run focused loop and `factorydelivery` tests; check boundary errors propagate with the record path, locator, and field.
- Runtime: assert invalid evidence causes no merge, ingest `stage_completed`, ingest `merge_completed`, loop `stage.completed`, loop `order.completed`, or backlog `done`. Assert a complete accepted record reaches the next stage.
- Assert ordered event sequences for validation failure, merge failure, queued merge success, and final advancement rather than checking only event presence.
- Verify implementation `blocked`, quality `blocked`, and quality `reject` park for defined control decisions without false backlog completion, and verify a normal non-factory stage with no delivery file follows its existing completion path.
