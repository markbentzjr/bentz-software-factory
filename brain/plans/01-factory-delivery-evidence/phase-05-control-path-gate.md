# Phase 5: Close manual control bypasses

Back to [[plans/01-factory-delivery-evidence/overview]]

## Goal

Make force-advance and pending-review approval obey the same contract before either can merge or complete a factory stage.

## Changes

- `noodle/loop/control_scheduler.go`: validate before `controlAdvance` emits completion events or persists advancement.
- `noodle/loop/control_review.go`: validate a pending factory stage before approval can merge or advance it.
- `noodle/loop/control_test.go`: cover valid, invalid, and repaired records through both control paths.

## Data structures

- Reuse the shared `GateResult`; do not create a manual override or duplicate evidence rules.

## Routing

Use Codex with `gpt-5.4`; invoke `go-best-practices` and `testing`.

## Verification

- Static: focused control tests and vet pass.
- Runtime: issue force-advance and pending-review approval with missing evidence and prove neither path advances or merges. Repair the record and prove the same command path succeeds.
- Confirm diagnostics reach the caller and scheduler without converting a failed validation into an accepted stage.
