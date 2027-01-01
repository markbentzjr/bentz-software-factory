# Phase 5: Split writer exit, merge facts, and completion authorization

Back to [[plans/01-factory-delivery-evidence/overview]]

## Goal

Make canonical state represent writer-process exit, locator capture, landed merge facts, and evidence-authorized completion as separate facts, while the real dispatch planner blocks downstream work until authorization.

## Changes

- `noodle/internal/ingest/types.go`: add canonical event types for `stage_writer_exited`, `stage_record_locator_captured`, `stage_completion_authorized`, explicit evidence retry, topology amendment/replacement, topology repair, migration, and non-completion close paths needed by later phases.
- `noodle/internal/state/state.go`: add canonical stage status `writer_exited` and `merged`, exited-attempt metadata, merge fact storage keyed by immutable identity, append-only locator versions, evidence retry metadata, and durable approval metadata placeholders without implementing evidence policy. Make `writer_exited`, `merged`, and evidence-retry-bearing stages order-blocking in `IsBusy`/`OrderBusyIndex`.
- `noodle/internal/reducer/reducer.go` plus reducer/dispatch tests: make `stage_writer_exited` transition `running -> writer_exited` without completion, allow validated `stage_completed` from either `writer_exited` or approved/parked `review`, make capture events store full locators without lifecycle transition, make `merge_completed` transition `merging -> merged` without advancement, and make `stage_completion_authorized` the only `merged -> completed` path. Update `internal/dispatch/dispatch.go` tests/behavior so no downstream pending stage dispatches while those busy states exist. Keep reducer logic free of policy, git, network, and resolver calls.

## Data structures

- `WriterExitFact`: immutable identity, session/exit observation metadata, and observed exit time; it carries no evidence judgment.
- `MergeFact`: immutable identity, integration ref, pre/post integration heads, merged locator reference or full capture payload, and capture time.
- `CompletionAuthorization`: order/stage/attempt identity plus locator reference admitted by the loop gate.
- `EvidenceRetryNode`: resume action, locator reference, retry count, next retry time, backoff parameters, and last typed issues.

## Routing

Use Claude with `claude-opus-4-6` for the state-machine design review and Codex with `gpt-5.4` for reducer implementation. Invoke `go-best-practices` and `testing`.

## Verification

- Static: reducer, state, dispatch planner, and event registry tests pass; no factorydelivery import or policy dependency appears in the reducer.
- Runtime: table-drive `running -> writer_exited -> stage_completed(mergeable) -> merging -> merged -> stage_completion_authorized` and denial/no-authorization states. Prove `merge_completed` alone never completes a stage, activates the next stage, deletes evidence metadata, completes an order, or permits downstream dispatch.
- Prove a processless post-exit stage is not reset as stale merely because no session exists, `writer_exited` and evidence-retry states block the whole order in `PlanDispatches`, and non-factory orders can still be authorized immediately by the loop after a merge fact.
