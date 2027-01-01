# Phase 3: Define stage-aware eligibility

Back to [[plans/01-factory-delivery-evidence/overview]]

## Goal

Decide which contract fields each factory stage needs before it can advance, without coupling policy to loop side effects.

## Changes

- `noodle/factorydelivery/policy.go`: define the pure policy for a factory order's stage list, current task key, and parsed record. Require the `factory-issue -> quality -> reflect` sequence; require implementation/provenance fields after `factory-issue`; require all fields and an `accept` verdict after quality and before final order completion.
- `noodle/factorydelivery/policy_test.go`: test stage order, current-head matching, accept/reject/blocked behavior, ordinary orders, and every missing-field class.

## Data structures

- `Transition`: current task, next task, and whether the order is completing.
- `Decision`: allowed flag plus ordered validation issues. A single decision type gives normal, manual, and recovery callers the same policy.

## Routing

Use Codex with `gpt-5.4`. Keep policy deterministic and independent of I/O; use `boundary-discipline` and `foundational-thinking`.

## Verification

- Static: package tests and vet pass; the policy has no dependency on event logs or runtime state.
- Runtime: table-test that only the precise factory-stage transitions invoke evidence requirements and all unrelated orders preserve current behavior.
- Confirm a quality `reject` is recorded but never returns an allowed transition.
