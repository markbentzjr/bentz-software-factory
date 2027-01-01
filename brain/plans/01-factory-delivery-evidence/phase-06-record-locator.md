# Phase 6: Define authoritative record-location persistence and resolution

Back to [[plans/01-factory-delivery-evidence/overview]]

## Goal

Persist exact record locators and resolve committed delivery records deterministically across active worktrees, remote sync branches, pending review, merged recovery, retained/missing branches, control advancement, and close-incomplete preservation.

## Changes

- `noodle/factorydelivery/locate.go` and locator tests: implement typed locator capture/resolution, committed-content reads, branch-head versus writer-recorded commit handling, merged-record containment proof, blob digest comparison, ambiguity detection, typed `record_unavailable` failures, and post-merge mainline lookup.
- `noodle/internal/state/state.go` and `noodle/internal/ingest/types.go`: persist versioned locator metadata on stage nodes, merge recovery nodes, and pending-review nodes, and carry it in completion/merge/review/control event payloads so control and crash recovery do not reconstruct it from ephemeral session state.
- `noodle/worktree/commands_merge.go` and merge tests: return durable merge result metadata (integration ref, post-merge integration head, and enough information to compute the merged record commit) before cleanup can delete source refs.

## Data structures

- `RecordLocator`: schema version, order/stage/class identity, record path, capture state/source/time, worktree name/path, local branch, remote sync branch, merge mode, mainline ref, writer diagnostic commits, runtime branch head, record commit/blob digest, merge commit, merged record commit/blob digest, and preservation ref when present.
- `LocatedRecord`: committed Markdown bytes, record commit, authoritative location kind, blob digest, containment proof, and repair lineage.
- `LocationFailure`: typed as missing, ambiguous, unreadable, containment-unproven, or unavailable-before-merge, with enough detail for a scheduler decision.

## Routing

Use Codex with `gpt-5.4`; invoke `go-best-practices` and `testing`.

## Verification

- Static: focused locator, state serialization, and merge-result tests plus vet pass.
- Runtime: use temporary git repositories to prove the resolution table in the overview. Verify pre-merge validation and merge invocation pin the exact captured branch/sync head, any post-capture branch movement fails stale/ambiguous, post-merge validation reads the exact merge commit, rebased record commits are resolved by merged-commit containment, writer-recorded commits are diagnostic rather than proof, repair/rework stages capture their own locators, and missing pre-merge lineage can never complete.
- Confirm control advancement snapshots and validates the locator before killing any active session, the synthetic control cook preserves that locator, ambiguous candidates fail closed, and merge capture happens before cleanup can delete the only source ref.
