# Phase 4: Gate normal stage completion

Back to [[plans/01-factory-delivery-evidence/overview]]

## Goal

Stop normal factory stage completion before worktree merge or advancement when the committed delivery record fails phase 3 policy.

## Changes

- `noodle/loop/cook_completion.go`: load the record committed at the active worktree branch head and invoke the shared policy before emitting successful completion or merging. Recheck from the common advancement function before persisting stage/order completion.
- `noodle/loop/cook_completion_factory_delivery_test.go`: add focused normal-completion tests using committed temporary worktrees for valid evidence, missing evidence, stale head, and rejected quality.

## Data structures

- `GateResult`: the phase-3 decision plus the record reference used for diagnostics.
- Existing loop completion events remain unchanged for successful non-factory stages.

## Routing

Use Codex with `gpt-5.4`; invoke `go-best-practices` and `testing`.

## Verification

- Static: run focused loop and `factorydelivery` tests; check boundary errors propagate with the record path and field.
- Runtime: assert rejected evidence causes no merge, `stage.completed`, `order.completed`, or backlog `done`. Assert a complete accepted record reaches the next stage.
- Verify a normal non-factory stage with no delivery file follows its existing completion path.
