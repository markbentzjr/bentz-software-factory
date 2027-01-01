# Phase 8: Close manual control bypasses

Back to [[plans/01-factory-delivery-evidence/overview]]

## Goal

Make force-advance, pending-review approval, and non-completion control decisions obey the same evidence contract before either can merge, advance, or close a factory order.

## Changes

- `noodle/loop/control_scheduler.go`: resolve and validate before `controlAdvance` kills any active session; preserve the locator in the synthetic cook; validate again before completion events or persisted advancement. Provide explicit abort/requeue/park/escalation/close-incomplete control behavior without an evidence override.
- `noodle/loop/control_review.go`: validate a pending factory stage from its persisted locator before approval can merge or advance it. Revalidate after repair instead of trusting the prior failed snapshot.
- `noodle/loop/control_test.go`: cover valid, invalid, unavailable, repaired, control-advance-after-kill, blocked implementation, rejected quality, blocked quality, close-incomplete, and no-hidden-override paths through both control paths.

## Data structures

- Reuse `GateResult`; schema v1 has no override object or flag.
- `ControlDisposition`: retry, rework, abort, park, escalate, or close-incomplete. Close-incomplete uses cancel/skip-style terminal control rather than advancement. Each records actor/control path and reason and never mutates evidence verdicts.

## Routing

Use Codex with `gpt-5.4`; invoke `go-best-practices` and `testing`.

## Verification

- Static: focused control tests and vet pass.
- Runtime: issue force-advance and pending-review approval with missing evidence and prove neither path advances or merges. Repair the record and prove the same command path succeeds.
- Prove control advance validates and snapshots the locator before killing the active session, then reuses that locator after the kill.
- Prove legal non-completion decisions remain possible, none marks the backlog item done, close-incomplete preserves the only committed `reject`/`blocked` record ref, diagnostics reach the caller and scheduler, and no hidden bypass converts failed validation into an accepted stage.
