# Phase 8: Enforce the gate in normal completion and merge advancement

Back to [[plans/01-factory-delivery-evidence/overview]]

## Goal

Enforce schema-v1 evidence before canonical completion for factory orders while mergeable work can still be dispatched, merged, retried, repaired, parked, or closed incomplete.

## Changes

- `noodle/loop/cook_completion.go`: after blocking `stage_message` handling and before emitting ingest `stage_completed`, resolve the committed locator, obtain a fresh resolution snapshot, evaluate policy, and deny before any completion/merge side effect. For mergeable work emit the locator-carrying pre-merge completion only after validation passes; for non-mergeable factory work deny means no ingest `stage_completed` at all.
- `noodle/loop/merge_cycle.go`: record merge facts before authorization. On merge success emit ingest `merge_completed` with integration ref/head/locator, leave canonical state `merged`, then run the shared post-merge authorization helper before emitting ingest `stage_completion_authorized`. On resolver unavailability leave the stage `merged`; on validation/control denial park with the merged locator; never roll back a landed merge.
- `noodle/loop/loop_test.go` or focused loop test files: use temporary repositories and fake resolvers to test normal completion, pre-merge denial, merge failure, queued/direct merge success, post-merge resolver unavailability, post-merge validation denial, post-merge authorization, stale PR head, final advancement, and unchanged non-factory behavior.

## Data structures

- `CompletionValidationResult`: allow, validation failure, schema-valid control outcome, or unverified, plus typed issues and the locator used.
- `GateEvent`: loop diagnostic `factory.delivery_gate_denied` carrying order, stage, denial class, locator, and ordered issue codes.
- `MergeFactPayload`: integration ref, post-merge integration head, merged record commit/blob digest, and locator captured before cleanup.

## Routing

Use Claude with `claude-opus-4-6` for loop integration and Codex with `gpt-5.4` for mechanical implementation; invoke `go-best-practices` and `testing`.

## Verification

- Static: focused loop tests, full Noodle test suite, and vet pass.
- Runtime: prove the exact overview event order for validation failure, merge failure, merge fact capture, post-merge denial/authorization, non-mergeable denial, and final advancement. Denied attempts must produce no new ingest `stage_completed`, no merge enqueue/invocation, no authorization, no loop `stage.completed`, no loop `order.completed`, and no backlog `done`.
- Prove a resolver outage after merge leaves canonical state `merged`, retries freshly, never invents a second merge fact, and can later authorize without rewriting history. Prove a factory order cannot advance to `reflect` or backlog completion without a current accept while ordinary orders still obey existing rules.
