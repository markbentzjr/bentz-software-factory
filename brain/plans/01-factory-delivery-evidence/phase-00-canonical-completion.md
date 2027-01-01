# Phase 0: Split merge facts from completion authorization

Back to [[plans/01-factory-delivery-evidence/overview]]

## Goal

Make canonical state represent a landed merge as a fact separate from evidence-authorized stage completion, so post-merge validation happens before completion rather than after the reducer has already completed the stage or order.

## Changes

- `noodle/internal/ingest/types.go`: add canonical event types for `stage_completion_authorized` and the later explicit non-completion close path. Keep event names snake_case and document that merge completion is a fact, not advancement.
- `noodle/internal/state/state.go`: add canonical stage status `merged`, preserve locator/merge-fact storage needed by that status, and treat `merged` as busy/non-terminal.
- `noodle/internal/reducer/reducer.go` and reducer tests: change `merge_completed` so it records integration ref/head/locator and transitions `merging -> merged` without advancing or completing. Reduce `stage_completion_authorized` as the only `merged -> completed`/order-advancement transition. Keep reducer logic free of evidence policy, git, network, and resolver calls.

## Data structures

- `StageMerged`: durable state meaning integration advanced but evidence authorization is still pending.
- `CompletionAuthorization`: order/stage identity plus the locator revision admitted by the loop gate.
- `MergeFact`: integration ref, post-merge integration head, merged record commit/blob, and capture time.

## Routing

Use Claude with `claude-opus-4-6` for the state-machine design review and Codex with `gpt-5.4` for reducer implementation. Invoke `go-best-practices` and `testing`.

## Verification

- Static: reducer and state tests pass; event registry tests include the new events; no factorydelivery import or policy dependency appears in the reducer.
- Runtime: table-drive the exact sequences `stage_completed(mergeable) -> merge_completed -> stage_completion_authorized` and denial/no-authorization states. Prove `merge_completed` alone never completes a stage, activates the next stage, deletes pending evidence metadata, or completes an order.
- Prove non-factory orders can still be authorized immediately by the loop after a merge fact, preserving their existing externally visible behavior.
