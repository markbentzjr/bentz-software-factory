# Phase 5: Define authoritative record-location resolution

Back to [[plans/01-factory-delivery-evidence/overview]]

## Goal

Resolve the committed delivery record deterministically across active worktrees, remote sync branches, pending review, merged recovery, retained/missing branches, and control advancement.

## Changes

- `noodle/factorydelivery/locate.go`: implement typed record-locator capture and resolution, including committed-content reads, ambiguity detection, typed `record_unavailable` failures, and post-merge mainline lookup.
- `noodle/factorydelivery/locate_test.go`: cover local worktree branch, remote sync branch, pending-review metadata, already-merged branch-present, already-merged branch-missing, retained branch, deleted/missing branch, ambiguous candidates, and control-advance-after-kill fixtures.
- `noodle/internal/state/state.go`: add durable typed locator metadata for stages/pending review so control and crash recovery do not reconstruct it from ephemeral session state.

## Data structures

- `RecordLocator`: order/stage identity, record path, worktree name/path, local branch, remote sync branch, merge mode, record commit, merged factory commit, and locator source.
- `LocatedRecord`: committed Markdown bytes, record commit, authoritative location kind, and repair lineage.
- `LocationFailure`: typed as missing, ambiguous, unreadable, or unavailable-before-merge, with enough detail for a scheduler decision.

## Routing

Use Codex with `gpt-5.4`; invoke `go-best-practices` and `testing`.

## Verification

- Static: focused locator tests and vet pass.
- Runtime: use temporary git repositories to prove the resolution table in the overview. Verify pre-merge repair targets the original branch/sync lineage, post-merge repair targets a follow-up branch from mainline, and missing pre-merge lineage can never complete.
- Confirm control advancement snapshots and validates the locator before killing any active session, and the synthetic control cook preserves that locator.
