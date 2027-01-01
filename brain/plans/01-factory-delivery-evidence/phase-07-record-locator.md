# Phase 7: Define minimized record-location persistence and resolution

Back to [[plans/01-factory-delivery-evidence/overview]]

## Goal

Persist exact record coordinates once, pass typed references everywhere else, and resolve committed delivery records deterministically across merge, review, control, migration, and recovery.

## Changes

- `noodle/factorydelivery/locate.go` and locator tests: implement typed locator capture/resolution, committed-content reads, branch-head versus writer-diagnostic handling, merged-record containment proof, blob digest comparison, physical-merge recovery evidence, ambiguity detection, and typed `record_unavailable` failures.
- `noodle/internal/state/state.go` and `noodle/internal/ingest/types.go`: persist append-only versioned `RecordLocator` values on stage nodes and use typed `LocatorRef` in merge recovery, pending review, evidence retry, approval, migration, and control event payloads.
- `noodle/internal/reducer/reducer.go`: validate locator references structurally, store full locators only from capture events, reject mismatched stage/attempt/version references, and preserve older locator versions as audit history.

## Data structures

- `RecordLocator`: schema version, immutable order/stage/attempt/class identity, locator version, record path, capture state/source/time, worktree name, source kind/ref/head, integration ref/pre-merge head, record commit/blob digest, merge commit/merged record commit/blob digest, and optional preservation ref/commit.
- `LocatorRef`: schema version, order ID, stage ID, attempt ID, and locator version only.
- `LocationFailure`: missing, ambiguous, unreadable, containment-unproven, stale, or unavailable-before-merge, with scheduler-actionable detail.

## Routing

Use Codex with `gpt-5.4`; invoke `go-best-practices` and `testing`.

## Verification

- Static: focused locator, state serialization, reducer, and merge-result tests plus vet pass.
- Runtime: use temporary Git repositories to prove the overview resolution table. Verify pre-merge validation and merge invocation pin exact captured heads, post-capture movement fails stale/ambiguous, post-merge validation reads exact merge commits, rebased record commits resolve by containment, repair/rework attempts capture independent locators, and missing pre-merge lineage can never complete.
- Prove downstream payloads carry `LocatorRef` rather than copied Git coordinates, writer diagnostics remain CLI-only, stale references fail closed, and control advancement captures validated lineage before killing a session.
