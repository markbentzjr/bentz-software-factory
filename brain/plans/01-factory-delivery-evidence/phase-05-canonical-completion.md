# Phase 5: Split writer exit, merge facts, and completion authorization

Back to [[plans/01-factory-delivery-evidence/overview]]

## Goal

Make canonical state represent writer-process exit, locator capture, landed merge facts, and evidence-authorized completion as separate facts, while the real dispatch planner blocks downstream work until authorization.

## Changes

- `noodle/internal/ingest/types.go`: add canonical event types for `stage_writer_exited`, `stage_record_locator_captured`, `stage_completion_authorized`, explicit evidence retry, topology amendment/replacement, topology repair, migration, and non-completion close paths needed by later phases.
- `noodle/internal/state/state.go`: add canonical stage status `writer_exited` and `merged`, exited-attempt metadata, merge fact storage keyed by immutable identity, append-only locator versions, evidence retry metadata, and durable approval metadata placeholders without implementing evidence policy. Define separate per-order eligibility and global execution-capacity predicates; `writer_exited`, `merged`, active review, migration, and evidence-retry states block only the same order, while only launch-reserved and live/adopted writer attempts consume worker capacity.
- `noodle/internal/reducer/reducer.go` plus reducer/dispatch tests: make `stage_writer_exited` transition `running -> writer_exited` without completion, allow validated `stage_completed` from `writer_exited` or a pre-merge parked `review`, make capture events store full locators without lifecycle transition, and make `merge_completed` transition `merging -> merged` without advancement. A post-merge park preserves lifecycle `merged` and its merge fact while a pending-review overlay blocks dispatch. Its approval sequence is fresh validation -> `stage_review_approved` -> `stage_completion_authorized`; it never emits `stage_completed` or re-enters `merging`. `stage_completion_authorized` remains the only `merged -> completed` path. Keep reducer logic free of policy, git, network, and resolver calls.
- `noodle/internal/dispatch/dispatch.go` tests/behavior: use order-blocking state to prevent downstream dispatch without adding parked/retry-waiting orders to global capacity. A launch reservation counts until a durable launch failure/reset or running process fact resolves it.

## Data structures

- `WriterExitFact`: immutable identity, session/exit observation metadata, and observed exit time; it carries no evidence judgment.
- `MergeFact`: immutable identity, integration ref, pre/post integration heads, merged locator reference or full capture payload, and capture time.
- `CompletionAuthorization`: order/stage/attempt identity plus locator reference admitted by the loop gate.
- `EvidenceRetryNode`: resume action, locator reference, retry count, next retry time, backoff parameters, and last typed issues.
- `ReviewResumeAction`: `pre_merge_completion` for a parked writer-exited stage or `post_merge_authorization` for a parked stage whose merge fact remains canonical.

## Routing

Use Claude with `claude-opus-4-6` for the state-machine design review and Codex with `gpt-5.4` for reducer implementation. Invoke `go-best-practices` and `testing`.

## Verification

- Static: reducer, state, dispatch planner, and event registry tests pass; no factorydelivery import or policy dependency appears in the reducer.
- Runtime: table-drive `running -> writer_exited -> stage_completed(mergeable) -> merging -> merged -> stage_completion_authorized` and denial/no-authorization states. Prove `merge_completed` alone never completes a stage, activates the next stage, deletes evidence metadata, completes an order, or permits downstream dispatch.
- Prove pre-merge approval resumes through `stage_completed`, while post-merge approval uses `stage_review_approved -> stage_completion_authorized` with no second merge. A reducer test rejects post-merge authorization without the matching durable merge fact and `resume_action`.
- Prove a processless post-exit stage is not reset as stale merely because no session exists; order-blocking retry/merge/review states do not consume global capacity, while launch-reserved and live/adopted writers do. Non-factory orders can still be authorized immediately by the loop after a merge fact.
