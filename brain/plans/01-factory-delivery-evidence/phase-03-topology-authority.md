# Phase 3: Make canonical topology authoritative and regenerate legacy projection

Back to [[plans/01-factory-delivery-evidence/overview]]

## Goal

Remove positional dual-write synchronization as a live mutation mechanism, define canonical scheduler amendment/replacement before reverse sync disappears, and keep the external orders projection strictly legacy-compatible.

## Changes

- `noodle/loop/canonical_checkpoint.go` and `noodle/loop/state_orders.go`: confine legacy-to-canonical synthesis to initial bootstrap or explicit disaster recovery, assign deterministic legacy stage IDs during that import, delete live reverse-sync behavior, and make runtime admission/mutation planning read canonical state rather than `orders.json`.
- `noodle/internal/reducer/reducer.go` and topology tests: implement `order_topology_amended` and `order_topology_replaced` with expected topology versions, immutable stage IDs, atomic pending-suffix amendment, busy/terminal-stage immutability, terminal replacement history, removal of legacy superseded-cook cancellation as an admission side effect, and fail-closed validation for omitted or redefined busy stages.
- Scheduler skill/prompt/schema examples and scheduler-repair prompt: require exact round-trip of order-level `noodle_topology_version`, retained-stage `noodle_stage_id`, `noodle_attempt_id` when present, and `factory_stage_class`. New stages must not copy retained identity and must provide a class. Repair prompts preserve the same contract; missing or changed correlation fields reject the proposal before canonical mutation.
- `noodle/internal/projection/projection.go` and projection/dispatch/control caller tests: regenerate complete `orders.json` as an external legacy-valid projection, map canonical statuses only through the documented compatibility mapping, place canonical IDs/classes/status detail in `extra`, and migrate dispatch/pending-review/control/order-preparation callers to canonical state. Runtime mutation callers no longer write orders first, and a missing/corrupt projection is regenerated rather than treated as corrupt scheduler input.

## Data structures

- `CanonicalTopology`: ordered identity-bearing stage list plus per-order topology version.
- `TopologyAmendment`: expected version, retained-stage identity correlation, exact pending-suffix operations, pre-minted stage IDs, and class metadata.
- `TopologyReplacement`: external order ID, terminal predecessor generation identity, replacement topology, fresh pre-minted IDs, and canonical replacement-history reference.
- `SchedulerCorrelationContract`: opaque required order/stage metadata for retained stages, with validation rules separating retained stages from newly proposed stages.
- `LegacyOrderProjection`: complete derived view using only the existing external status enum, never a mutation source while canonical state exists.

## Routing

Use Claude with `claude-opus-4-6` for the redesign review and Codex with `gpt-5.4` for caller migration. Invoke `go-best-practices` and `testing`. If implementation changes a scheduler skill file, use `skill-creator` during this phase.

## Verification

- Static: projection, checkpoint, reducer, dispatch, and state-order tests pass. Live loop code no longer calls reverse synchronization after canonical bootstrap, and `orders.json` always validates under the existing `orderx` enum.
- Runtime: prove insertion/reset/reorder round-trips from canonical state into a complete projection, scheduler amendment cannot drop or mutate a busy/terminal stage, terminal replacement preserves retired topology history, and dispatch uses canonical identity rather than positional legacy rows.
- Run scheduler amendment and scheduler-repair round trips with retained active stages. Prove all correlation fields survive byte-for-byte, omitted/mutated fields are rejected without a topology event, and newly added stages receive fresh IDs only at admission.
- Write or alter a stale legacy/projection row in a test after bootstrap and prove the next mutation does not erase canonical-only locator, migration, class, or approval metadata. Startup regenerates projection from canonical state before dispatch.
