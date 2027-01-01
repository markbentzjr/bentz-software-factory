# Phase 5: Split merge facts from completion authorization

Back to [[plans/01-factory-delivery-evidence/overview]]

## Goal

Make canonical state represent a landed merge as a fact separate from evidence-authorized stage completion, preserving the accepted root fix from the prior revision.

## Changes

- `noodle/internal/ingest/types.go`: add canonical event types for `stage_completion_authorized`, explicit evidence retry, topology repair, migration, and non-completion close paths needed by later phases.
- `noodle/internal/state/state.go`: add canonical stage status `merged`, merge fact storage keyed by immutable identity, evidence retry metadata, and durable approval metadata placeholders without implementing evidence policy.
- `noodle/internal/reducer/reducer.go` and reducer tests: make `merge_completed` transition `merging -> merged` without advancement and make `stage_completion_authorized` the only `merged -> completed` path. Keep reducer logic free of policy, git, network, and resolver calls.

## Data structures

- `MergeFact`: immutable identity, integration ref, pre/post integration heads, merged locator reference, and capture time.
- `CompletionAuthorization`: order/stage/attempt identity plus locator reference admitted by the loop gate.
- `EvidenceRetryNode`: resume action, locator reference, retry count, next retry time, backoff parameters, and last typed issues.

## Routing

Use Claude with `claude-opus-4-6` for the state-machine design review and Codex with `gpt-5.4` for reducer implementation. Invoke `go-best-practices` and `testing`.

## Verification

- Static: reducer and state tests pass; event registry tests include new events; no factorydelivery import or policy dependency appears in the reducer.
- Runtime: table-drive `stage_completed(mergeable) -> merge_completed -> stage_completion_authorized` and denial/no-authorization states. Prove `merge_completed` alone never completes a stage, activates the next stage, deletes evidence metadata, or completes an order.
- Prove non-factory orders can still be authorized immediately by the loop after a merge fact, preserving externally visible behavior.
