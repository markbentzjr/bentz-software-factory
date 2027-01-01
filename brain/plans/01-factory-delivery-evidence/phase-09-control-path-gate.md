# Phase 9: Enforce control exits, audit, and evidence preservation

Back to [[plans/01-factory-delivery-evidence/overview]]

## Goal

Apply the same evidence rules to pending-review approval, rejection/request-changes, manual advancement, abort/park/retry decisions, and close-incomplete while preserving negative evidence before destructive cleanup.

## Changes

- `noodle/loop/control.go` and control schema/types: extend disposition commands with `actor`, `reason`, `stage_index`, `stage_class`, and `mode` fields, add `abort-order`, `close-incomplete`, and `repair-stage`, and define typed control acknowledgements for validation denial. Schema v1 gains no override action.
- `noodle/loop/control_review.go`: validate before pending-review approval and deny before ingest `stage_review_approved`, ingest `stage_completed`, merge enqueue/invocation, or any kill/cleanup; approval retains the pending-review node in an approved state, including locator/metadata, until canonical completion or terminal disposition removes it so a crash cannot strand a review stage. Preserve locator and negative evidence before rejection/request-changes force cleanup, make canonical disposition durable first, and fail the command if preservation cannot be verified.
- `noodle/loop/control_scheduler.go` and `noodle/loop/control_orders.go`: validate and snapshot the locator before control advancement kills an active session; implement actor/reason abort-order and close-incomplete ordering, ingest/reducer support for atomic `stage_repair_planned` retry/rework/quality-retry insertion, unfinished-stage cancellation, completed-history preservation, safe merging/merged handling, preservation refs, and prevention of loop completion/backlog `done`.
- `noodle/worktree` cleanup/prune paths and focused control tests: treat `refs/noodle/factory-evidence/` as retained negative evidence, never erase the only blocked/rejected copy through force cleanup, branch deletion, patch equivalence, or GC, and cover the ordered denial/cleanup sequences.

## Data structures

- `ControlDisposition`: retry implementation, implementation repair/rework, direct quality retry, park, escalate, abort, or close-incomplete, with actor and reason.
- `CloseIncompletePayload`: order/stage identity, actor, reason, locator, preservation ref, and whether a landed merge exists.
- `EvidencePreservationRef`: `refs/noodle/factory-evidence/<order-id>/<stage-index>/<preserved-commit>` plus the commit it protects and the verification result.

## Routing

Use Claude with `claude-opus-4-6` because this is state-machine and destructive-cleanup logic; invoke `go-best-practices` and `testing`.

## Verification

- Static: focused control tests, worktree tests, full test suite, and vet pass.
- Runtime: prove denied pending-review approval leaves pending review intact and emits no approval/completion/merge/authorization/backlog completion. Prove denied control advancement does not kill the active session, destroy the locator, emit ingest `stage_completed`, or advance canonical state.
- Prove allowed approval/control advancement follow the exact ordered sequences in the overview. Prove rejection and request-changes preserve refs before cleanup. Prove abort-order denies merged/merging stages, terminalizes only the current unfinished pre-merge stage as failed, leaves downstream pending stages available for explicit requeue/repair, and emits no completion. Prove repair-stage enforces typed quality blocker legality and that one `stage_repair_planned` event atomically terminalizes/resets/inserts implementation repair/rework or quality retry at the exact positions in the overview without duplicating after restart. Prove close-incomplete validates actor/reason, refuses unsafe unknown in-flight merging, preserves refs, kills only when safe, emits `order_closed_incomplete` before cleanup, cancels unfinished stages, leaves completed stages untouched, marks the order cancelled, emits no loop `order.completed`, never calls backlog `done`, and survives cleanup/GC with negative evidence intact.
