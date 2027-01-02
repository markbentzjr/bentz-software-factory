# Phase 8: Implement external resolution and pure transition policy

Back to [[plans/01-factory-delivery-evidence/overview]]

## Goal

Resolve external PR heads and durable evidence references at one boundary, then make factory advancement decisions in a pure milestone policy.

## Changes

- `noodle/factorydelivery/resolve.go` and `github_resolver.go`: define resolver inputs, snapshots, per-reference results, resolver failures, and the production git/GitHub implementation. Keep shell operations thin and require a fresh snapshot for every transition attempt.
- `noodle/factorydelivery/policy.go`: implement pure milestone policy for classified stage history, current transition, typed record, locator status, and resolution snapshot. Preserve implementation-before-quality-before-reflection semantics without imposing adjacency.
- `noodle/factorydelivery/policy_test.go` and resolver tests: use hermetic fakes for current/stale/missing/inaccessible/unsupported references, network/auth/rate-limit failures, repeated implementation/quality stages, rejection, blocked outcomes, stale review, and inserted recovery/decision stages.

## Data structures

- `ResolutionSnapshot`: resolver-observed PR head, typed per-reference results, resolver detail, and observation time.
- `ReferenceResult`: reference identity, typed status, observed revision/metadata, and detail.
- `Decision`: `allow`, `repair_required`, `park_for_decision`, or `unverified`, plus ordered validation/resolution issues.

## Routing

Use Codex with `gpt-5.4`; invoke `go-best-practices` and `testing`.

## Verification

- Static: focused resolver/policy tests and vet pass. Policy and schema code have no I/O or runtime imports.
- Runtime: prove network unavailability maps to `unverified`, stale observed heads and missing references are snapshot data, resolver failure prevents a decision, and snapshots are never reused across attempts.
- Confirm only a current `accept` authorizes `reflect` or final completion, direct quality retry is limited to typed temporary blocker classes, missing implementation evidence requires implementation repair, and negative outcomes feed legal control decisions.
