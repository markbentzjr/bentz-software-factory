# Phase 2: Introduce immutable stage and attempt identity

Back to [[plans/01-factory-delivery-evidence/overview]]

## Goal

Replace positional identity with immutable stage and attempt IDs across canonical state, dispatch, pending review, merge recovery, control payloads, and evidence metadata before any inserted stage exists.

## Changes

- `noodle/internal/state/state.go` and `noodle/internal/ingest/types.go`: add `StageID`, immutable `AttemptID`, topology version, and identity fields on stage/pending-review/merge-recovery nodes and event payloads. Keep `stage_index` as ordering/display metadata only.
- `noodle/internal/reducer/reducer.go` and `noodle/loop/canonical_checkpoint.go`: add the deterministic `canonical_identity_upgraded` import mutation for existing snapshots. It assigns stable IDs to every current/historical stage and attempt and remaps pending-review/approval, merge-recovery, retry, locator ownership, and replacement-history references in one executor-owned snapshot transaction before any lifecycle reconciliation. Ambiguous or unsupported snapshots remain unchanged and block factory recovery/dispatch.
- `noodle/internal/dispatch/dispatch.go`, `noodle/loop/model_routing.go`, `noodle/loop/cook_spawn.go`, and identity-bearing control/pending-review/merge-recovery callers: plan and dispatch by canonical stage ID, persist resolved provider/model/inheritance/Devin role/config revision in the executor-owned `dispatch_requested` mutation before spawn, carry identity in cook handles, include it in the prompt header, pass `NOODLE_STAGE_ID`/`NOODLE_ATTEMPT_ID` in dispatch environment variables, and remove positional lookup authority from those caller surfaces.

## Data structures

- `StageID`: opaque Git-safe `st-` plus 16 hex characters, minted from order ID, mutation ID, and mutation-local ordinal.
- `AttemptID`: opaque Git-safe `at-` plus 16 hex characters, minted from stage ID and per-stage attempt sequence.
- `TopologyVersion`: per-order monotonically increasing version included in topology-changing mutations.
- `LegacyIdentityUpgrade`: deterministic snapshot-generation mapping from legacy order/stage/attempt positions to immutable IDs, including remapped dependent-node references and an idempotency key.
- `RoutingAssignment`: provider, model, inherited-model flag, Devin role, and routing/config revision pinned to one immutable attempt before process launch.

## Routing

Use Claude with `claude-opus-4-6` for the data-model migration review and Codex with `gpt-5.4` for mechanical caller updates. Invoke `go-best-practices` and `testing`.

## Verification

- Static: state serialization, reducer, dispatch, prompt, and control schema tests pass. No canonical event uses numeric index as its lookup key.
- Runtime: load a legacy canonical snapshot containing a processless running factory stage and prove identity upgrade persists before `stage_writer_exited` can emit. Include pending-review, approved-review, merge-recovery, locator-less attempt, and replacement-history references; prove the remapped refs still resolve after restart and repeated upgrade is a no-op.
- Runtime: insert a stage between existing stages in a test topology and prove prior stage/attempt IDs, pending review, merge recovery, and locators still resolve to the same logical stages.
- Prove compatibility index input is translated to immutable identity inside the control boundary and never persisted as authority. Prove IDs are safe in preservation ref names.
- Prove dispatch routing and role reservation are durable before spawn, and a failed launch releases capacity without erasing the attempt's assignment history.
