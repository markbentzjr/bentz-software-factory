# Phase 12: Build the normal completion and merge advancement gate

Back to [[plans/01-factory-delivery-evidence/overview]]

## Goal

Implement schema-v1 evidence enforcement for normal completion and merge advancement behind the shared disabled rollout flag, while mergeable work can still be dispatched, merged, retried, repaired, parked, or closed incomplete after parity is enabled.

## Changes

- `noodle/loop/cook_completion.go`: on writer result, emit `stage_writer_exited` before `processStageMessage`, completion/merge disposition, or policy. Capture the committed locator before evaluation or blocking-message parking, resolve it, obtain a fresh resolution snapshot, evaluate policy, and deny before any completion/merge side effect. Create durable evidence retry state for `unverified` in canonical `writer_exited` instead of parking for fake approval.
- `noodle/loop/merge_cycle.go`: use structured merge facts, emit ingest `merge_completed` through the mutation executor with the full merged locator capture, leave canonical state `merged`, then run shared post-merge authorization before ingest `stage_completion_authorized`. With enforcement disabled, the same path immediately authorizes after recording non-blocking diagnostics. Never roll back a landed merge.
- `noodle/loop` focused completion/merge tests: use temporary repositories and fake resolvers for writer-exit capture ordering, normal completion, pre-merge denial, merge failure, queued/direct merge success, post-merge resolver outage, retry backoff, post-merge validation denial, authorization, stale PR head, downstream dispatch blocking, final advancement, and unchanged non-factory behavior.

## Data structures

- `CompletionValidationResult`: allow, validation failure, schema-valid control outcome, or unverified, plus typed issues and optional locator reference.
- `GateEvent`: loop diagnostic `factory.delivery_gate_denied` carrying immutable identity, optional locator reference, denial class, ordered issue codes, and `enforced`; flag-off diagnostics set `enforced: false` and cannot change lifecycle outcomes.
- `EvidenceRetrySchedule`: 30 second initial delay, doubling backoff, 10 minute cap, 12 attempt maximum, and injected-clock next retry time.

## Routing

Use Claude with `claude-opus-4-6` for loop integration and Codex with `gpt-5.4` for mechanical implementation; invoke `go-best-practices` and `testing`.

## Verification

- Static: focused loop tests, full Noodle test suite, and vet pass.
- Runtime: prove exact overview event order for writer exit, capture, validation failure, merge failure, merge fact capture, post-merge denial/authorization, non-mergeable denial, evidence retry, and final advancement. With enforcement disabled, prove a factory merge records `merge_completed` followed by `stage_completion_authorized` even when diagnostics report invalid evidence. Denied attempts with enforcement enabled produce no new ingest `stage_completed`, no merge enqueue/invocation, no authorization, no loop completion, and no backlog `done`.
- Prove no minimized locator reference is emitted before capture is durable, resolver outage uses bounded backoff with fresh snapshots, `writer_exited`/`merged` retry states block downstream dispatch, the implementation remains test-only behind the rollout flag until phase 15, ordinary orders still obey existing rules, and no production enforcement is enabled before control/recovery parity.
