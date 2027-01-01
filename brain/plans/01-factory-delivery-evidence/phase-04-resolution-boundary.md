# Phase 4: Implement the external resolution boundary

Back to [[plans/01-factory-delivery-evidence/overview]]

## Goal

Resolve external PR heads and durable evidence references at an explicit boundary, returning typed snapshots and failures that the pure policy can consume.

## Changes

- `noodle/factorydelivery/resolve.go`: define resolver inputs, `ResolutionSnapshot`, per-reference result types, resolver-level failure types, and the resolver interface. Include offline/network-unavailable semantics and require a fresh snapshot for each transition attempt.
- `noodle/factorydelivery/github_resolver.go`: implement the production resolver using git/GitHub boundary operations for PR head and reference resolution. Keep this shell thin; do not put policy decisions in it.
- `noodle/factorydelivery/resolve_test.go`: use hermetic fake resolvers for current head, stale head, missing reference, inaccessible reference, unsupported reference, per-reference unverified, network failure, authentication failure, rate limiting, resolver error, and ambiguous target state.

## Data structures

- `ResolveInput`: typed record, record locator, target repository coordinates, PR reference, expected head, and evidence references.
- `ReferenceResult`: reference identity, typed status (`resolved`, `missing`, `inaccessible`, `unsupported`, or `unverified`), observed revision/metadata, and detail.
- `ResolutionFailure`: typed resolver failure (`network_unavailable`, `authentication_unavailable`, `rate_limited`, `git_unavailable`, or `resolver_error`) plus retryable detail.

## Routing

Use Codex with `gpt-5.4`; invoke `go-best-practices` and `testing`.

## Verification

- Static: focused resolver tests and vet pass. Interface boundaries are typed and do not leak loop/scheduler types.
- Runtime: prove policy tests can run entirely against fake snapshots with no network, git, GitHub, or filesystem access. Prove network unavailability maps to `unverified` rather than malformed evidence or rejection.
- Confirm stale observed head and missing/inaccessible references are data in the snapshot, while resolver failure prevents a policy decision and triggers revalidation on retry. Snapshots are never reused across transition attempts.
