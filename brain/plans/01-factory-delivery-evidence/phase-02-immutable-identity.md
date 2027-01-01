# Phase 2: Introduce immutable stage and attempt identity

Back to [[plans/01-factory-delivery-evidence/overview]]

## Goal

Replace positional identity with immutable stage and attempt IDs across canonical state, dispatch, pending review, merge recovery, control payloads, and evidence metadata before any inserted stage exists.

## Changes

- `noodle/internal/state/state.go` and `noodle/internal/ingest/types.go`: add `StageID`, immutable `AttemptID`, topology version, and identity fields on stage/pending-review/merge-recovery nodes and event payloads. Keep `stage_index` as ordering/display metadata only.
- `noodle/internal/reducer/reducer.go`: resolve canonical mutations by stage/attempt identity, validate referenced identity structurally, mint deterministic IDs for admitted topology mutations, and preserve IDs across reorder/reset/insertion.
- `noodle/internal/dispatch/dispatch.go`, `noodle/loop/model_routing.go`, `noodle/loop/cook_spawn.go`, and identity-bearing control/pending-review/merge-recovery callers: plan and dispatch by canonical stage ID, carry identity in cook handles, include it in the prompt header, pass `NOODLE_STAGE_ID`/`NOODLE_ATTEMPT_ID` in dispatch environment variables, and remove positional lookup authority from those caller surfaces.

## Data structures

- `StageID`: opaque Git-safe `st-` plus 16 hex characters, minted from order ID, mutation ID, and mutation-local ordinal.
- `AttemptID`: opaque Git-safe `at-` plus 16 hex characters, minted from stage ID and per-stage attempt sequence.
- `TopologyVersion`: per-order monotonically increasing version included in topology-changing mutations.

## Routing

Use Claude with `claude-opus-4-6` for the data-model migration review and Codex with `gpt-5.4` for mechanical caller updates. Invoke `go-best-practices` and `testing`.

## Verification

- Static: state serialization, reducer, dispatch, prompt, and control schema tests pass. No canonical event uses numeric index as its lookup key.
- Runtime: insert a stage between existing stages in a test topology and prove prior stage/attempt IDs, pending review, merge recovery, and locators still resolve to the same logical stages.
- Prove compatibility index input is translated to immutable identity inside the control boundary and never persisted as authority. Prove IDs are safe in preservation ref names.
