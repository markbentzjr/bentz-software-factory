# Phase 13: Build control exits, approval durability, and evidence preservation

Back to [[plans/01-factory-delivery-evidence/overview]]

## Goal

Apply the same evidence rules to pending-review approval, rejection/request-changes, manual advancement, abort/park/retry decisions, and close-incomplete while making canonical pending review the single authority and preserving negative evidence before destructive cleanup.

## Changes

- `noodle/loop/control.go` and control schema/types: extend disposition commands with `actor`, `reason`, immutable `stage_id`/`attempt_id`, `before_stage_id`, `stage_class`, and `mode`; add `abort-order`, `close-incomplete`, `repair-stage`, and `retry-migration`; translate compatibility index input at the boundary. `retry-migration` is valid only for a failed migration and revalidates durable inputs/refs before returning it to pending. Schema v1 gains no evidence override action.
- `noodle/loop/control_review.go` and `noodle/loop/pending_review.go`: validate before approval, persist versioned approved pending-review state only in canonical state, regenerate `pending-review.json` as a derived compatibility projection, rebuild the in-memory map from canonical state, and make the canonical pending-review reconciler the sole restart/resume owner for approved-but-not-yet-completed reviews. Pre-merge approval resumes through `stage_completed`; post-merge approval validates the retained merge fact and emits `stage_review_approved` followed directly by `stage_completion_authorized`. Preserve negative evidence before rejection/request-changes cleanup and fail commands when preservation cannot be verified.
- `noodle/loop/control_scheduler.go`, `noodle/loop/control_orders.go`, and `noodle/worktree` cleanup/prune paths: implement atomic identity-bearing repair insertion, safe abort/close ordering, capture-before-kill control advancement, preservation refs without positional identity, merged/merging safety rules, and retention of `refs/noodle/factory-evidence/` through cleanup/GC.

## Data structures

- `ApprovalState`: schema version, approved time, actor, reason, locator reference, validated record blob digest, resolver snapshot time, and last validation diagnostic.
- `ControlDisposition`: retry implementation, implementation repair/rework, direct quality retry, park, escalate, abort, or close-incomplete, with actor/reason and immutable target identity.
- `MigrationRetryRequest`: order ID, expected topology version, actor/reason, and the durable input/ref checks needed to transition failed migration back to pending.
- `EvidencePreservationRef`: `refs/noodle/factory-evidence/<order-id>/<stage-id>/<attempt-id>/<preserved-commit>` plus protected commit and verification result.

## Routing

Use Claude with `claude-opus-4-6` because this is state-machine and destructive-cleanup logic; invoke `go-best-practices` and `testing`.

## Verification

- Static: focused control, pending-review ownership, state serialization, worktree, full suite, and vet pass.
- Runtime: prove denied approval leaves canonical pending review intact and emits no approval/completion/merge/authorization/backlog completion. Prove pre-merge approval resumes through `stage_completed`, while post-merge approval uses `stage_review_approved -> stage_completion_authorized` without `stage_completed` or another merge. Prove restart distinguishes never-approved from approved-but-not-yet-completed, the canonical reconciler resumes exactly once with fresh validation, `pending-review.json` is never reloaded as authority, and the memory map cannot diverge as an independent store. Prove denied control advancement does not kill a session or advance canonical state.
- Prove migration reset cannot leave an active pending-review node targeting a retired quality/reflect attempt, and the retry-migration command cannot unblock dispatch before successful migration or write evidence itself.
- Prove rejection/request-changes preserve refs before cleanup, repair insertion uses immutable IDs and expected topology version, close-incomplete cancels unfinished stages without completion/backlog done, cleanup/GC never erases the only negative-evidence copy, and this control gate remains behind the same disabled rollout flag until phase 15 parity enablement.
