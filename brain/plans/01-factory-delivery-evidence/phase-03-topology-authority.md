# Phase 3: Make canonical topology authoritative and regenerate legacy projection

Back to [[plans/01-factory-delivery-evidence/overview]]

## Goal

Remove positional dual-write synchronization as a live mutation mechanism so inserted, reset, reordered, and metadata-bearing stages cannot be erased by unrelated legacy writes.

## Changes

- `noodle/loop/canonical_checkpoint.go`: confine legacy-to-canonical synthesis to initial bootstrap or explicit disaster recovery, assign deterministic legacy stage IDs during that import, and delete live reverse-sync behavior.
- `noodle/loop/state_orders.go` and `noodle/internal/projection/projection.go`: make `orders.json` a complete output projection of canonical topology, including immutable IDs/class metadata, exact insertion/reordering, and stage status. Runtime mutation callers no longer write orders first.
- `noodle/loop/pending_review.go` and dispatch/control callers: read canonical topology directly and use projection only as an external view. Focused tests replace legacy dual-write expectations.

## Data structures

- `CanonicalTopology`: ordered identity-bearing stage list plus per-order topology version.
- `LegacyOrderProjection`: complete derived view, never a mutation source while canonical state exists.
- `BootstrapImport`: one-way legacy input with deterministic IDs, original ordering, and explicit provenance.

## Routing

Use Claude with `claude-opus-4-6` for the redesign review and Codex with `gpt-5.4` for caller migration. Invoke `go-best-practices` and `testing`.

## Verification

- Static: projection, checkpoint, dispatch, and state-order tests pass. Live loop code no longer calls reverse synchronization after canonical bootstrap.
- Runtime: prove insertion/reset/reorder round-trips from canonical state into a complete projection and dispatch uses canonical identity rather than positional legacy rows.
- Write or alter a stale legacy/projection row in a test after bootstrap and prove the next mutation does not erase canonical-only locator, migration, class, or approval metadata. Startup regenerates projection from canonical state.
