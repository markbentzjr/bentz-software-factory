# Phase 0: Serialize canonical mutations and define snapshot recovery

Back to [[plans/01-factory-delivery-evidence/overview]]

## Goal

Create the single canonical mutation owner and make its crash contract real before any evidence, topology, migration, or merge authorization logic depends on it.

## Changes

- `noodle/loop/canonical_mutation.go`: add `CanonicalMutationExecutor`, mutation envelope validation, mutex serialization, reducer application, snapshot-first persistence, in-memory commit, projection regeneration trigger, and idempotency-key handling.
- `noodle/loop/loop.go`: route `emitEvent` and `emitEventChecked` through the executor without changing caller behavior yet. Keep loop lifecycle events outside canonical mutation.
- `noodle/loop/canonical_checkpoint.go` and focused tests: make startup load the versioned snapshot/effect ledger through the same contract and regenerate missing or stale projections before dispatch.

## Data structures

- `CanonicalMutation`: event type, payload, mutation ID, actor/reason when required, and immutable identity fields when present.
- `MutationResult`: applied or duplicate outcome, canonical event ID, projection status, and typed validation failure.
- `DurableSnapshot`: existing canonical state plus effect ledger, now treated as the only cross-restart mutation evidence.

## Routing

Use Claude with `claude-opus-4-6` for the ownership/crash design review and Codex with `gpt-5.4` for implementation. Invoke `go-best-practices` and `testing`.

## Verification

- Static: focused executor/checkpoint tests, `go test ./...`, and vet pass. A static test or architecture check proves reducer application and snapshot writes are centralized in the executor.
- Runtime: crash-injection tests before snapshot write, after snapshot write before projection write, and after projection write. Prove the first applies nothing, the second restores canonical state and regenerates projection, and duplicate mutation IDs do not apply twice.
- Prove the executor does not introduce an event journal dependency and no recovery path claims an internal event stream exists.
