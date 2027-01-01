# Phase 12: Enforce the gate in normal completion and merge advancement

Back to [[plans/01-factory-delivery-evidence/overview]]

## Goal

Enforce schema-v1 evidence before canonical completion for factory orders while mergeable work can still be dispatched, merged, retried, repaired, parked, or closed incomplete.

## Changes

- `noodle/loop/cook_completion.go`: after blocking `stage_message` handling and before ingest `stage_completed`, resolve the committed locator, obtain a fresh resolution snapshot, evaluate policy, and deny before any completion/merge side effect. Create durable evidence retry state for `unverified` instead of parking for fake approval.
- `noodle/loop/merge_cycle.go`: use structured merge facts, emit ingest `merge_completed` through the mutation executor, leave canonical state `merged`, then run shared post-merge authorization before ingest `stage_completion_authorized`. Never roll back a landed merge.
- `noodle/loop` focused completion/merge tests: use temporary repositories and fake resolvers for normal completion, pre-merge denial, merge failure, queued/direct merge success, post-merge resolver outage, retry backoff, post-merge validation denial, authorization, stale PR head, final advancement, and unchanged non-factory behavior.

## Data structures

- `CompletionValidationResult`: allow, validation failure, schema-valid control outcome, or unverified, plus typed issues and locator reference.
- `GateEvent`: loop diagnostic `factory.delivery_gate_denied` carrying immutable identity, locator reference, denial class, and ordered issue codes.
- `EvidenceRetrySchedule`: 30 second initial delay, doubling backoff, 10 minute cap, 12 attempt maximum, and injected-clock next retry time.

## Routing

Use Claude with `claude-opus-4-6` for loop integration and Codex with `gpt-5.4` for mechanical implementation; invoke `go-best-practices` and `testing`.

## Verification

- Static: focused loop tests, full Noodle test suite, and vet pass.
- Runtime: prove exact overview event order for validation failure, merge failure, merge fact capture, post-merge denial/authorization, non-mergeable denial, evidence retry, and final advancement. Denied attempts produce no new ingest `stage_completed`, no merge enqueue/invocation, no authorization, no loop completion, and no backlog `done`.
- Prove resolver outage uses bounded backoff with fresh snapshots, never emits synthetic approval, can later resume without rewriting history, and parks for control only after the retry budget or changed denial class. Prove ordinary orders still obey existing rules.
