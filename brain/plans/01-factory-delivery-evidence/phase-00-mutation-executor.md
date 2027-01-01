# Phase 0: Serialize canonical mutations and define snapshot recovery

Back to [[plans/01-factory-delivery-evidence/overview]]

## Goal

Create the single canonical mutation owner, durable applied-mutation evidence, and complete writer-ownership boundary before any evidence, topology, migration, or merge authorization logic depends on them.

## Changes

- `noodle/loop/canonical_mutation.go`: add `CanonicalMutationExecutor`, mutation envelope validation, mutex serialization, durable-registry duplicate/conflict handling, reducer application on a cloned state, snapshot-first persistence, in-memory commit only after persistence, projection regeneration trigger, and typed caller results.
- `noodle/internal/reducer/snapshot.go` and snapshot tests: extend the versioned durable snapshot with the append-only `AppliedMutationRegistry`; prove entries are atomic with their state transition and survive restart.
- `noodle/loop` canonical-writer inventory/migration tests: route `emitEventChecked` through the executor, remove or eliminate unchecked canonical emission, and enumerate dispatch-time routing/role assignment, stale-dispatch reconciliation, pending-review reconciliation, schedule recovery/bootstrap, completion cleanup/failure metadata, order promotion/amendment/replacement, merge reconciliation, control paths, and legacy reverse-sync remnants as writers that must be executor-owned or deleted in later phases.

## Data structures

- `CanonicalMutation`: event type, payload, deterministic mutation ID, payload digest, actor/reason when required, and immutable identity fields when present.
- `MutationResult`: applied, duplicate-applied, or conflict outcome; canonical event ID; projection status; and typed validation/persistence failure.
- `AppliedMutationRegistry`: durable mutation ID to mutation type, event ID, payload digest, actor/reason, and applied time.
- `DurableSnapshot`: canonical state, effect ledger, and applied-mutation registry as the only cross-restart mutation evidence.

## Routing

Use Claude with `claude-opus-4-6` for the ownership/crash design review and Codex with `gpt-5.4` for implementation. Invoke `go-best-practices` and `testing`.

## Verification

- Static: focused executor/checkpoint tests, `go test ./...`, and vet pass. A static test or architecture check proves reducer application, snapshot writes, and `l.canonical` assignment are centralized in the executor except read-only bootstrap/disaster import.
- Runtime: crash-injection tests before snapshot write, after snapshot write before projection write, and after projection write. Prove the first applies nothing, the second restores canonical state and regenerates projection, exact duplicate mutation IDs do not apply twice even when no effects exist, and payload mismatches fail closed.
- Prove callers can distinguish applied, duplicate, conflict, and persistence failure; no canonical caller logs and suppresses executor failure; no recovery path claims an internal event stream exists.
