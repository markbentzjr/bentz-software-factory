---
id: 01-factory-delivery-evidence
created: 2027-01-01
status: active
---

# Factory delivery evidence gate

## Context

The `factory-issue` stage writes a Markdown delivery record, then the `quality` stage appends its review and emits a `stage_message`. Noodle currently advances from stage completion without checking that the record contains either contribution. A later `reflect` stage may not have the earlier conversation, and `stage_message` is session-scoped. The durable audit record must therefore become the source of truth and advancement must validate it.

This revision keeps the evidence-state-machine direction, but corrects the canonical completion architecture first: a merge fact is not stage completion, completion authorization is a separate canonical transition, migration has a runtime owner, control exits are explicit, and locator/schema semantics are precise enough to implement without fabrication.

## Scope

Included:

- Define and validate a versioned, machine-readable contract in the existing `factory/deliveries/<order-id>.md` file.
- Require implementation evidence and an explicit external-provenance applicability decision before an implementation milestone can count as delivered.
- Require a durable quality outcome before the quality milestone can count as reviewed; only a current `accept` authorizes `reflect` or final completion.
- Split merge facts from completion authorization in canonical state so post-merge validation happens before canonical completion, not after it.
- Apply the same gate to normal completion, manual advancement, pending-review approval, merge completion, close-incomplete, and crash recovery.
- Define stage classification, resolver, record-locator persistence, migration ownership, repair ownership, blocked/rejected outcomes, control exits, and exact event ordering.
- Fail closed for factory orders with absent, malformed, stale, unavailable, ambiguous, or incomplete records.

Explicitly excluded:

- Persisting screenshots, probe logs, and other temporary artifacts. That is backlog item 2. This plan requires durable references for gate-critical claims but does not add an artifact store.
- Changing quality-review judgment criteria, GitHub merge policy, or the meaning of `stage_message` for non-factory orders.
- Retroactively inventing evidence or review outcomes for completed historical deliveries.
- A general backlog-completion outbox or artifact-store redesign. Crash durability is defined for the evidence gate; existing completion side-effect recovery remains outside this plan except where the gate must not emit it.
- Any production implementation in this planning PR.

## Durable record contract

Keep one Markdown file as the canonical record. Add strict YAML frontmatter under a versioned `factory_delivery` key; keep detailed review notes in the existing Markdown sections. Do not create a second authoritative sidecar.

Always required implementation identity fields:

- `schema_version: 1` and matching `order_id`.
- Issue URL and target repository URL.
- `implementation.status` set to `delivered` or `blocked`.
- `external_provenance.applicability` set to `applicable` or `not_applicable`, with a rationale in either case.
- Optional `migration` provenance when a field was backfilled: actor/control path, timestamp, reason, and durable source references. Transcripts and `stage_message` payloads are not durable sources.

Conditional implementation delivery fields:

- For `implementation.status: delivered`, implementation branch, pull-request URL, and target PR head commit observed by the implementation writer are required.
- For `implementation.status: blocked`, those three fields are optional. They must be present when the corresponding object honestly exists, but absent when no branch, PR, or head was created. Empty strings, explicit nulls, and sentinel URLs such as `blocked` are invalid. Absence means "not created or not known"; it never means delivered.
- A delivered implementation requires at least one verification entry with the exact command or check, its result, and a durable evidence reference, such as a target-repository path at the recorded commit, CI run, or committed fixture. A bare claim such as "tests passed" or a `%TEMP%` path is not evidence.
- A blocked implementation records the evidence that does exist but is not required to invent successful verification. Its verification entries may document failed or incomplete checks when those entries are clearly marked negative.

Blocked implementation evidence must be actionable:

- `implementation.blocker.class` is one of `required_input`, `external_dependency`, `human_only`, `target_repo_protection`, `verification_unavailable`, or `other`.
- `implementation.blocker.detail` and `implementation.blocker.next_action` are non-empty.
- `implementation.partial_work.disposition` is one of `none`, `local_clone`, `unpushed_branch`, `pushed_branch`, or `draft_pr`. A non-`none` disposition requires a location; branch/commit/PR fields are required only when applicable to that disposition.
- The writer may include branch, PR URL, or target head for blocked work if they exist. The schema must not force fabrication when they do not.
- `implementation.history` is an append-only list of prior implementation outcomes. Repair/rework moves the prior implementation outcome into history before updating current delivery/blocked fields; a later `delivered` result is a new audited outcome and never erases a prior `blocked` outcome.

External provenance rules:

- When applicable, one or more claim records are required with exact authoritative URL, verification date or durable capture, scoped object, claim, what the source establishes, and any conflict resolution needed.
- Not-applicable provenance requires a rationale and cannot carry a contradictory claim list.

Required quality fields:

- All implementation and provenance fields above remain valid according to their conditional rules.
- A non-empty `## Quality Review` section and structured `quality_review.current` fields for verdict (`accept`, `reject`, or `blocked`), attempt ID, reviewer, review date, reviewed PR head, and concise evidence summary.
- `quality_review.current.reviewed_head` must match both the implementation-record target PR head and the resolver-observed current PR head for an `accept` to be current. Only a current `accept` authorizes `reflect` or final completion. `reject` and `blocked` are durable control outcomes, not successful evidence.
- `quality_review.history` is an append-only list of prior review attempts. A quality retry or post-rework review moves the prior current attempt into history before writing a new current attempt; it never edits the prior verdict, reviewed head, blocker, or evidence summary. A later `accept` is therefore a new audited attempt tied to its own head, not mutation of a `reject`/`blocked` outcome.
- Existing quality details remain in the Markdown body, including acceptance assessment, verification/check classification, adjacent-PR assessment, and concerns.

Quality blocker classification is evidence owned by the quality writer:

- `quality_review.current.blocker.class` is required for quality `blocked` and is one of `temporary_external_unavailable`, `verification_unavailable`, `missing_implementation_evidence`, `reviewer_input_required`, or `other`.
- `quality_review.current.blocker.basis` must cite the durable evidence or missing evidence that caused the classification.
- Direct quality retry is legal only for `temporary_external_unavailable` or `verification_unavailable` with a basis. `missing_implementation_evidence` requires implementation repair first. `reviewer_input_required` parks for a decision. `other` or absent classification fails closed to a scheduler/control decision; it is not an automatic retry.
- Scheduler/control may record why it chose retry, repair, park, abort, or close-incomplete, but cannot reclassify the quality writer's evidence or edit a prior `reject`/`blocked` attempt into `accept`; only a new quality attempt can produce a later current accept under the state machine.

Schema version 1 has **no override field and no override path**. Abort, requeue, park, escalation, and close-incomplete are explicit control decisions and never mutate a `reject`/`blocked` outcome into an `accept`.

## Validation architecture and ownership

Validation has four separately owned surfaces:

1. **Pure schema validation** in `noodle/factorydelivery/record.go`. Input is committed Markdown bytes and expected order identity. Output is a typed record plus ordered field issues. It checks presence, shape, version, unknown keys, contradictory values, date/URL formats, conditional delivery/blocked/provenance/quality rules, and internal consistency. It performs no filesystem, git, GitHub, network, loop, or scheduler I/O.
2. **Repository/locator boundary validation** in `noodle/factorydelivery/locate.go`. Input is a typed locator and repository boundary. Output is committed Markdown bytes, observed branch/head/commit facts, containment proof, or a typed locator failure. It is the only layer that reads factory git objects.
3. **External resolver validation** in `noodle/factorydelivery/resolve.go` and `github_resolver.go`. Input is the typed record plus target repository coordinates, PR reference, expected head, and evidence references. Output is a timestamped `ResolutionSnapshot` or typed resolver failure. Per-reference results are `resolved`, `missing`, `inaccessible`, `unsupported`, or `unverified`; resolver-level failures are `network_unavailable`, `authentication_unavailable`, `rate_limited`, `git_unavailable`, or `resolver_error`.
4. **Pure transition policy** in `noodle/factorydelivery/policy.go`. Input is stage classification/history, current transition, typed record, locator status, and resolution snapshot. Output is `allow`, `repair_required`, `park_for_decision`, or `unverified`, plus ordered issues. It performs no I/O and never calls the resolver itself.

Policy-to-denial mapping is exact: `repair_required` maps to diagnostic class `validation_failure`, `park_for_decision` maps to `control_required`, and `unverified` maps to `unverified`. `allow` is the only result that can emit a completion/merge event.

The composed validation helper lives in `noodle/factorydelivery/validation.go`. It wires schema, locator, resolver, and policy results together but does not make the pure validator boundary-aware. The writer-facing command is implemented in `noodle/cmd_factory_delivery.go` and registered from `noodle/root.go` as `noodle factory-delivery validate <order-id> --stage-index <n>`. Writers run it after committing the record and before yielding; dispatch supplies the exact stage index because repeated task keys are ambiguous. It validates the committed worktree head, reports schema/locator/external resolution problems with nonzero exit status, and writes no canonical runtime state. A schema-valid implementation `blocked` or quality `reject`/`blocked` record may exit zero because it is well-formed negative evidence; the runtime policy, not the writer CLI, decides that it cannot advance. The runtime still revalidates independently; writer success is not self-certification.

Network or GitHub unavailability is not malformed evidence and not a quality rejection. It is `unverified`: the transition is not allowed, the stage is preserved for scheduler-controlled retry, and every resume, approval, control retry, or reconciliation revalidates against a fresh snapshot. A snapshot may be used only within the transition attempt that produced it; it is not durable proof of a later head.

Hermetic tests use fake locators and resolvers. Required cases are current head, stale head, missing reference, inaccessible reference, unsupported reference, per-reference unverified, resolver network failure, ambiguous locator, and proof that pure schema/policy tests perform no I/O.

## Authoritative factory stage classification

A factory delivery order is an order whose initial stage is classified as implementation. New factory orders must write the explicit extra key `factory_stage_class` on every stage. Legacy active orders may lack it only until migration classifies them. The classifier is deterministic and uses both the declared class and task/skill shape; disagreement is invalid.

| Declared class | Required task/skill shape | Evidence role |
| --- | --- | --- |
| `implementation` | task `factory-issue`, skill `factory-issue` | Initial implementation/provenance evidence |
| `implementation_repair` | task `factory-issue`, skill `factory-issue` | Repairs incomplete or malformed implementation evidence |
| `implementation_rework` | task `factory-issue`, skill `factory-issue` | Changes implementation after rejection or staleness |
| `quality` | task `quality`, skill `quality` | Initial quality outcome |
| `quality_retry` | task `quality`, skill `quality` | Repeated quality review after legal retry conditions |
| `reflect` | task `reflect`, skill `reflect` | Reflection; no evidence mutation |
| `recovery` | task `oops`, skill `oops` | Infrastructure/recovery work; no milestone evidence by itself |
| `scheduler_decision` | empty task and skill, non-empty prompt | Scheduler-inserted decision point; no milestone evidence by itself |

Repeated `factory-issue` stages are legal implementation evidence stages even when they use the base `implementation` class. `implementation_repair` and `implementation_rework` are audit distinctions, not separate evidence owners. Repeated quality stages are legal only under the quality state machine; `quality_retry` is the preferred audit label after a legal direct retry.

Legacy classification is exact and narrow: `factory-issue`+`factory-issue` maps to `implementation`, `quality`+`quality` maps to `quality`, `reflect`+`reflect` maps to `reflect`, and `oops`+`oops` maps to `recovery`. Any other key in a factory order, a missing class after migration, a mismatched task/skill pair, or a declared class inconsistent with its shape fails closed. Ordinary non-factory `execute -> quality -> reflect` orders are out of scope and remain ungated because their initial stage is not implementation-classified.

The scheduler owns writing these classes when it constructs factory orders. `controlAddStage` and migration/repair controls must preserve or supply them. Policy tests must cover repeated implementation, repair, rework, quality retry, reflect, recovery, scheduler decision, unknown keys, and mismatched names.

## Canonical completion architecture

The root architectural rule is that **merge facts and completion authorization are different canonical facts**. The reducer owns state transitions only; it must not call policy, git, GitHub, network, or the resolver. The loop owns policy evaluation and emits canonical events only at pre-completion points.

Canonical terms:

- Ingest `stage_completed` with `mergeable: true` means the stage execution reached the merge lifecycle. It moves the stage to `merging`; it is not successful advancement.
- Ingest `merge_completed` means the factory integration branch actually advanced. It records the merge fact, integration ref, post-merge head, and locator, and moves the stage to a new canonical `merged` status. It must **not** mark the stage completed, advance the next stage, delete evidence metadata, or complete the order.
- New ingest `stage_completion_authorized` means the evidence gate allowed a merged stage to complete. Only this event transitions `merged -> completed`, activates the next pending stage, or completes the order in canonical state.
- Ingest `stage_completed` with `mergeable: false` remains the canonical completion event for non-mergeable stages, but the factory gate runs before it is emitted.
- Loop `stage.completed` and loop `order.completed` are downstream lifecycle projections emitted only after canonical completion. `advanceAndPersist` is a projection/side-effect owner, not a validation gate.

Pre-completion integration points:

1. **Pre-merge gate.** In `handleCompletion`, after blocking `stage_message` handling and before emitting ingest `stage_completed` or enqueueing/merging, resolve the live record locator, read the committed record, resolve external state, and evaluate policy. A denial emits the audit event and park/retry path; it must not emit `stage_completed`, enqueue merge, invoke the merge operation, emit `merge_completed`, authorize completion, emit loop completion, or mark backlog done.
2. **Post-merge pre-authorization gate.** After the merge worker reports success, the loop first emits ingest `merge_completed` with the captured integration ref/head so the physical merge fact is crash-durable. It then re-reads the exact merged record lineage, takes a fresh resolver snapshot, and evaluates policy before emitting ingest `stage_completion_authorized`. This gate lives in the shared merged-stage authorization path used by `drainMergeResults`, direct non-queue merge completion, pending-review approval, and reconciliation. It is not inside `advanceAndPersist` after canonical completion.
3. **Non-mergeable gate.** Before emitting ingest `stage_completed` with `mergeable: false`, validate the committed record and policy. Denial means no canonical completion.
4. **Control gate.** Pending-review approval validates before ingest `stage_review_approved`; control advancement validates and snapshots the locator before killing any active session. A denial performs no kill, approval, merge, or canonical completion. Approval records an approved pending-review state but must not delete the pending-review locator/metadata; that metadata is removed only by the subsequent canonical completion/disposition event.
5. **Recovery gate.** Startup/cycle reconciliation of canonical `merged` stages uses the same post-merge authorization path. Startup recovery of old `merging` stages first re-establishes whether the merge fact landed, emits `merge_completed` only for a proven landed merge, and then enters the same authorization path.
   For non-factory orders this recovery path auto-allows and emits `stage_completion_authorized`; it never leaves ordinary orders stranded in `merged` after a crash.

For non-factory orders, policy auto-allows after the merge fact and the loop immediately emits `stage_completion_authorized`; their external behavior remains unchanged. The canonical split is general because merge fact and completion are genuinely distinct for all orders, but only factory evidence policy can deny authorization.

Post-merge denial outcomes are explicit:

- `unverified`: the stage remains canonical `merged`; no park approval is required and no successful completion occurs. The cycle/reconcile path retries with a fresh snapshot. Resolver state is never cached as proof.
- `validation_failure`: emit the audit event and ingest `stage_review_parked` with the merged locator so repair/control can act. The physical merge is never rolled back by the gate.
- `control_required`: emit the audit event and ingest `stage_review_parked` with the schema-valid blocked/rejected outcome reference. Repair/rework/control decisions are explicit.

Pre-merge or non-mergeable `unverified` is also retryable rather than a human-only park. The loop emits ingest `stage_review_parked` with reason `evidence_resolution_unverified` and the captured locator, then reconciliation automatically revalidates that pending review with a fresh snapshot. A later denial updates the diagnostic; a later allow emits ingest `stage_review_approved` with actor `factory-delivery-gate` before the normal completion/merge sequence. Operator attention is required only when the denial class changes to `validation_failure` or `control_required`.

When parking a merged stage, the reducer may clear merge-in-progress metadata only after copying the merged locator and merge fact into durable stage/pending-review locator fields. A crash after `merge_completed` therefore never loses the knowledge that the merge landed.

## Factory-order evidence state machine

The required milestone order is implementation delivery before quality acceptance before reflection/final completion. It is not an adjacency requirement and not a literal one-shot `factory-issue -> quality -> reflect` pipeline.

Milestone rules:

The current PR lineage key is `(target repository, implementation branch, pull-request URL)` from the most recent completed implementation/repair/rework evidence stage. A pre-PR blocked record has no lineage key and cannot satisfy delivery. If a later delivered/rework record changes any component of that key, all evidence from the prior lineage is stale for future authorization even though it remains audit history.

1. The implementation milestone is current only when the most recent implementation/repair/rework stage for the current PR lineage produced a schema-valid `delivered` record and the resolver-observed PR head still equals the implementation-record target head. An earlier delivery does not survive a later `blocked`, failed, externally advanced, or otherwise stale implementation/rework outcome.
2. A quality `accept` is current only when its `reviewed_head` equals the implementation-record target head and the resolver-observed current PR head, and no implementation/repair/rework stage completed after that review.
3. Any later implementation or rework completion invalidates earlier quality outcomes for authorization purposes. A quality `reject` requires implementation rework before another quality pass. A quality `blocked` follows the typed blocker classification above.
4. Recovery and scheduler-decision stages may be inserted before or after repeated implementation or quality stages without violating milestone order. They cannot satisfy implementation or quality evidence by themselves.
5. `reflect` and final order completion are denied until the policy sees a current `accept` in the committed record. A stale, missing, rejected, blocked, or unverifiable outcome is insufficient.
6. Repeating `reflect` or inserting recovery after `reflect` does not remove the requirement that final completion recheck the current accept.

Blocked and rejected control state machine:

| Evidence state | Meaning | Legal control decisions | Prohibited result |
| --- | --- | --- | --- |
| implementation `blocked` | Required input, external dependency, or human-only step prevents delivery | Retry implementation after the blocker clears; insert repair/rework; abort the order; park for human/decision input; close incomplete | No quality milestone, no `reflect`, no successful order completion, no backlog `done` |
| quality `reject` | Reviewer substantively rejected the delivered PR | Insert/complete implementation rework, then a new quality pass; abort; park; close incomplete | No direct `reflect`, no backlog `done`, no editing the reject into accept |
| quality `blocked` | Reviewer could not obtain or evaluate required evidence | Direct quality retry only when the typed blocker permits it; otherwise implementation repair, escalation/park, abort, or close incomplete | No acceptance by default, no `reflect`, no backlog `done` |

Schema-valid negative outcomes are committed evidence. The gate and control plane must retain their branch, sync ref, or preservation ref until rework, escalation, or close-incomplete disposition is recorded. A cleanup path that would destroy the only copy of a `reject`/`blocked` record is invalid.

## Control exits, audit, and evidence preservation

The control-plane command surface is the existing NDJSON control API. Schema v1 adds no override command. `ControlCommand` gains optional `actor`, `reason`, `stage_index`, `stage_class`, and `mode` fields. `actor` and `reason` are required for every factory evidence disposition command; `prompt` remains human/scheduler feedback and cannot substitute for `reason`. Unsupported or contradictory stage classes fail closed.
For factory evidence repair, `stage_index` makes `requeue` stage-scoped. Omitting `stage_index` retains the existing non-factory order-level requeue behavior; there is no schema-v1 override path.
For `add-stage`, `stage_index` is the zero-based insertion position before the existing stage at that index; omitting it retains the existing append behavior for non-factory use. Factory scheduler-decision stages inserted before `reflect` must supply the explicit position.

Exact command/disposition mapping:

| Decision | Command surface | Stage/order disposition |
| --- | --- | --- |
| retry implementation | `requeue` with `order_id`, `stage_index`, `actor`, and `reason`; legal only for a failed/cancelled implementation-classified stage, a review stage parked solely for `unverified` resolution, or a review stage parked for implementation `blocked` when the actor/reason records that the typed blocker has cleared | Selected unfinished stage returns to `pending`; completed history and evidence remain unchanged; order returns to `active`; not terminal |
| implementation repair/rework | `repair-stage` with `order_id`, `stage_index`, `mode: implementation_repair` or `implementation_rework`, `actor`, `reason`, and optional `prompt` | The failed/parked evidence attempt is terminalized as `failed` if it is still `review`; a pending implementation-classified repair/rework stage is inserted immediately after the most recent implementation-classified stage in the current PR lineage and before any following quality/reflect stage; when the trigger is a quality outcome, a pending quality retry is also inserted immediately after that repair/rework stage and before `reflect`; order is `active`; not terminal |
| direct quality retry | `repair-stage` with `mode: quality_retry`, `actor`, and `reason`; legal only when the quality writer's typed blocker is `temporary_external_unavailable` or `verification_unavailable` with a basis | The prior quality attempt is terminalized as `failed` if still `review`; a pending `quality_retry` stage is inserted immediately after the most recent quality-classified stage and before the first following `reflect` stage; order is `active`; not terminal |
| park | existing `park-review` with `order_id`, `actor`, and `reason` | Current stage is `review`; downstream unfinished stages remain pending; order remains `active` but cannot dispatch past review; not terminal |
| escalate | `park-review` with actor/reason, optionally followed by `add-stage` for a `scheduler_decision` stage using exact positioning | Same parked state as park; escalation records why a decision is required; not terminal |
| abort active order | new `abort-order` with `order_id`, `actor`, and `reason` | Valid only before the stage is `merging`/`merged` or carries a merged locator fact. The current unfinished stage becomes `failed`, downstream unfinished stages remain pending, completed stages remain unchanged, and the order becomes `failed`. Explicit `requeue` or `repair-stage` is required for future work. No loop `order.completed` or backlog `done` |
| close incomplete/abandon | new `close-incomplete` with `order_id`, non-empty `actor`, and non-empty `reason` | Unfinished stages become `cancelled`, completed stages remain unchanged, pending review is removed, the canonical order becomes `cancelled`, and the legacy active-queue entry is removed only after the canonical close event is durable. No loop `order.completed` or backlog `done` |

Abort means the current attempt/order failed but may be explicitly requeued or repaired later. Close-incomplete means abandonment of this factory order as an audited non-completion decision; the scheduler must not silently requeue it as if successful or as ordinary retryable failed work. Neither mutates evidence verdicts. Existing `reject` and `request-changes` remain pending-review dispositions: `reject` is order-terminal failure unless explicitly requeued/repaired, while `request-changes` is stage-terminal failure pending scheduler repair. Both gain actor/reason audit and both use the preservation rules below.

Common denial-before-side-effect rule: every disposition first validates command shape, actor/reason, stage classification, current canonical state, and legal evidence transition. A denial writes only the control error acknowledgement and diagnostic audit event; it does not kill a session, create/delete a ref, emit a canonical stage/order event, clean a worktree, enqueue/invoke a merge, or change dispatch state.

Repair/retry sequence:

1. Validate the command and legal transition, including the quality writer's typed blocker class for direct quality retry.
2. Capture the current locator and preserve any committed negative evidence before mutation.
3. Emit one ingest `stage_repair_planned` event with a deterministic repair plan ID, order, target stage, mode, actor, reason, and exact mutations. The reducer atomically terminalizes a `review` target as `failed` when required while carrying forward any landed merge fact/locator, leaves already `failed`/`cancelled` history unchanged, resets a retry target to `pending`, or inserts the correctly positioned repair/rework/quality-retry stage. The insertion point is immediately after the most recent implementation-classified stage in the current PR lineage for implementation repair/rework, and immediately after the most recent quality-classified stage for quality retry; in either case the new stage is before the first following `reflect` stage. Generic `add-stage` without an explicit position is not sufficient for factory evidence repair.
4. The projection effect mirrors the canonical pipeline to legacy orders. Emit the control acknowledgement only after canonical state and the legacy projection agree.
5. A crash before ingest `stage_repair_planned` means no pipeline mutation happened and the command can retry idempotently. A crash after it means the terminalization/reset/insertion is already one durable canonical transition. Completed evidence history is never rewritten.

Abort-order sequence:

1. Validate actor, reason, order, and state. Deny when the current stage is `merging`/`merged` or its locator carries a landed merge fact; use repair, park, or close-incomplete there because a landed/unknown merge must not be hidden.
2. Capture the current locator and create/verify a preservation ref when committed negative evidence exists.
3. Kill an active session only after capture/preservation. Do not delete the worktree or branch yet.
4. Emit ingest `stage_failed` with actor, reason, and locator. The reducer marks the current unfinished stage failed and the order failed while leaving downstream pending stages and completed stages unchanged.
5. Only after that canonical event may preservation-safe cleanup remove the worktree. No completion events or backlog `done` are emitted.

Close-incomplete event sequence and safety rules:

1. Validate command shape, actor, and reason.
2. Capture the current record locator when one exists. If the current stage is `merging`, deny the command as temporarily unsafe until merge reconciliation reaches `merged` or `failed`; cancellation must not lose an unknown in-flight merge fact. If it is canonical `merged` or a parked/review stage whose locator carries a landed merge fact, closing is allowed but never rolls back the merge.
3. If the locator contains committed negative evidence, create and verify the preservation ref before killing or cleanup. The ref name is `refs/noodle/factory-evidence/<order-id>/<stage-index>/<preserved-commit>` and points at that same preserved commit: the branch-head commit that contains the record commit before merge, or the merged record/integration commit that proves the record when already in mainline. Including the commit in the name prevents one retry from overwriting another attempt's negative evidence.
4. Kill an active session only after locator capture. Remove no worktree and delete no branch before canonical closure is durable.
5. Emit ingest `order_closed_incomplete` with order, stage, actor, reason, locator, and preservation ref. The reducer cancels all unfinished stages, leaves completed stages untouched, removes pending review, marks the canonical order `cancelled`, and records the close metadata.
6. Only after that canonical event may cleanup remove a worktree directory and the legacy active-queue projection remove the order. Cleanup must not delete the preservation ref. Branch deletion is allowed only after verifying the preservation ref or mainline containment retains the record commit; close-incomplete itself never force-deletes the only negative-evidence ref.
7. No ingest `stage_completed`, ingest `stage_completion_authorized`, loop `stage.completed`, loop `order.completed`, or backlog `done` is emitted for the closed stage/order.

Existing `controlReject` and `controlRequestChanges` must use the same preservation rule before force-cleaning pending work. Their canonical rejection/change events must be durable before cleanup. If preservation ref creation or verification fails, the control command fails and destructive cleanup does not run. Worktree prune/GC paths must treat `refs/noodle/factory-evidence/` as negative-evidence retention and must not use patch equivalence or branch deletion to erase the only copy of blocked/rejected evidence.

Factory control advancement has one additional durability rule: because the existing manual advancement path bypasses merge, it must create and verify a preservation ref for the validated record lineage before killing the active session. The locator then refers to that retained commit even if the worktree is later cleaned. A factory control advance that cannot preserve the committed evidence is denied before the kill.

## Record locator persistence and read semantics

The gate reads committed content, never an event payload, transcript, uncommitted file, or mutable primary checkout. `local_branch`, `remote_sync_branch`, `branch_head`, and merge fields describe the factory repository delivery-record lineage; they are distinct from the target-repository implementation PR branch/head resolved externally. Locator schema version 1 is versioned and persisted in canonical state. It is stored on the stage node for durable stage history, copied into `MergeRecoveryNode` while merging/merged, and copied into `PendingReviewNode` whenever a stage is parked. Control advancement snapshots it before killing a session; synthetic cooks reuse it rather than reconstructing it.

Locator fields:

| Field | Meaning and requiredness |
| --- | --- |
| `schema_version`, `order_id`, `stage_index`, `factory_stage_class`, `record_path` | Always required |
| `capture_state` | `pre_merge`, `merged`, `pending_review`, or `control`; always required |
| `captured_at`, `locator_source` | Always required; source is writer-independent runtime capture |
| `worktree_name`, `worktree_path`, `local_branch` | Present when a local worktree/branch lineage exists; path may be absent after cleanup, name/branch are retained |
| `remote_sync_branch` | Required for remote merge mode, absent otherwise |
| `merge_mode`, `mainline_ref` | Required for mergeable stages; mainline is the integration branch selected by worktree configuration |
| `writer_branch_head`, `writer_record_commit` | Captured by writer validation as diagnostics only |
| `branch_head`, `record_commit`, `record_blob_sha256` | Required for pre-merge runtime capture from committed content |
| `merge_commit`, `merged_record_commit`, `merged_blob_sha256` | Required after a landed merge; absent before merge and never sentinel-filled |

`record_blob_sha256` and `merged_blob_sha256` are lowercase hex SHA-256 digests of the exact record bytes, independent of the repository object hash. `merge_commit` means the factory integration-ref head immediately after the serialized merge operation, even when the operation fast-forwarded rather than creating a merge object. `mainline_ref` means the integration branch selected by the worktree boundary: explicit configured branch first, remote HEAD second, then the existing `main` fallback. Validation never treats the dirty primary checkout files as evidence; it reads git objects at named commits.

Capture timing:

1. Writer validation records writer branch head and latest record-touching commit as diagnostics after the writer commits.
2. The pre-merge runtime gate independently reads current branch/sync head, computes the latest record-touching commit and blob digest, captures the locator, and includes it in the ingest `stage_completed` payload.
3. The merge boundary captures integration ref and post-merge head before cleanup can delete the source branch. It computes the latest record-touching commit and blob digest in that post-merge head and includes them in ingest `merge_completed`.
4. Parking, approval, control advancement, close-incomplete, rejection, and request-changes copy the current locator into their canonical payloads before destructive action.
5. Recovery never trusts ephemeral session state when a persisted locator exists.

Read semantics:

- Before merge, validation reads the record at the exact captured branch/sync head. The writer-recorded commit is diagnostic; the runtime never trusts it as proof. Because the writer has exited and the stage owns that lineage until merge/disposition, any branch-head change after capture is stale/external interference and fails closed. A retried or repaired attempt captures a new locator rather than reusing the old head.
- The merge boundary rechecks that the source branch/sync head still equals the captured pre-merge head before invoking merge. A mismatch emits no merge invocation and is typed `ambiguous`/`stale_locator`; it is never treated as a legal silent update.
- Immediately after merge, validation reads the record at the exact captured `merge_commit` and proves `merged_record_commit` is an ancestor of that commit and the blob digest matches the merged blob captured there. The normal merge operation may legally rebase the source branch, so `merged_record_commit` can differ from the pre-merge record commit even for the same blob; the post-merge commit/containment proof is authoritative. Later mainline movement is irrelevant to that stage's authorization.
- Repair, rework, and quality-update stages do not mutate or reinterpret an older stage locator. Each new stage/attempt captures its own pre-merge or control locator. Policy uses classified stage history to choose the latest legal evidence-bearing stage; containment of older merge commits in mainline is lineage proof, not permission to read a newer ambiguous blob for an old stage.
- The target PR head freshness rule is separate from factory record location. It always comes from the fresh external resolver snapshot for the current transition attempt.
- If the original pre-merge branch is missing and the merge never landed, there is no authoritative record; reconstruction/requeue or non-completion control is required. If the merge landed, absence of the original branch is not fatal because the merged commits are authoritative.
- Multiple candidate locators, disagreement about the record blob, inability to prove containment, or a missing preservation ref for negative evidence are typed `ambiguous`/`record_unavailable` failures. Resolution never guesses.

Resolution precedence applies only to legacy/recovery discovery when no exact persisted locator exists. Once a versioned locator exists, its pinned commits and preservation refs win over rediscovery. For discovery, use confirmed merged factory mainline lineage first, live active worktree locator second, pending-review locator third, remote sync branch fourth, exactly one unambiguous retained unmerged branch fifth, otherwise missing or ambiguous. An older merged record never outranks an unmerged current-stage update for the current milestone.

## Migration runtime ownership

Migration support lands before enforcement. The executable owner is a new loop-owned migration reconciler in `noodle/loop/factory_delivery_migration.go`; it is not just a helper package. The pure planner remains in `noodle/factorydelivery/migration.go`.

The central serialization choice is that **migration never writes delivery-record content directly**. Therefore no migration worktree, merge path, or per-order record-write lock is needed. Only classified evidence-owning stages write evidence. The migration reconciler classifies stages, preserves in-flight evidence refs, validates durable inputs, resets/inserts pipeline stages, and stores a validated `BackfillInput` in the inserted repair stage's `Extra["factory_backfill_input"]` for that stage to apply. This keeps writer/evidence ownership and normal merge/evidence enforcement intact.

Durable migration state is a versioned canonical `FactoryDeliveryMigrationNode` on the order node with states `pending`, `applying`, `completed`, or `failed`, deterministic plan ID, actor/reason, timestamps, locator/preservation metadata, and typed failure issues. It is not an untyped metadata string. The only writer of this state is the loop migration reconciler inside the serialized orders/canonical mutation path used by control operations. That serialized path is the locking primitive; concurrent external actors cannot claim migration because dispatch and control mutations are ordered through the same loop state transition.

Every durable migration transition is represented by ingest `factory_delivery_migration_updated`, carrying a deterministic migration plan ID, order, state, actor/reason, typed issues, and the exact stage classification/reset/insertion mutations. The reducer applies each event as one canonical transition; the legacy orders projection is then mirrored from canonical state. If a mutation cannot be represented in that event, migration fails rather than partially diverging canonical and legacy state. A crash in `applying` is safe because the event stream shows whether the final transition landed.

Runtime transition order:

1. During startup reconciliation, after canonical state/pending review/adopted sessions are loaded and stale dispatch state is reset, but before merging-stage recovery and before the first dispatch cycle, the loop scans active factory orders for missing schema-v1 evidence or missing stage classification.
2. An order needing migration is marked by a canonical migration node in state `pending`. Dispatch planning in `planCycleSpawns` adds every order whose migration node state is `pending`, `applying`, or `failed` to `blockedOrders` with reason `factory_delivery_migration`, so no legacy stage is redispatched before migration.
3. If a writer is active/adopted or the current stage is running/dispatching/merging, migration remains `pending` and performs no pipeline mutation. The writer may finish its current process, but the completion gate treats every non-`completed` migration state as non-advanceable. Once the writer exits and before merge/completion/redispatch, the same migration reconciler runs.
4. When no writer owns the lineage, the reconciler transitions `pending -> applying` inside the serialized orders/canonical mutation path. It classifies stages, captures/preserves locators and refs, validates durable `BackfillInput` where backfill is possible, and computes an idempotent plan.
5. When the plan is ready, the reconciler emits one `factory_delivery_migration_updated` transition to `completed` whose payload atomically classifies stages, upgrades never-started writer instructions, cancels/resets an exited in-flight attempt, inserts exactly positioned implementation repair/rework or quality retry stages, or makes no change when only classification was missing. Inserted repair stages carry the validated structured `BackfillInput`; they perform any actual record commit through the normal writer/commit/merge/evidence path.
6. The reducer applies that `completed` transition atomically and the projection effect mirrors it to legacy orders; only then does dispatch unblock. `completed` means the required classification/pipeline migration is durable, not that evidence is already valid; inserted or reset stages still pass the normal evidence gate. Failure emits the same event type with state `failed`, typed issues, and a control-visible reason; failed migration blocks dispatch rather than falling back to legacy behavior.
7. If the process crashes before `applying`, nothing happened. If it crashes in `applying`, startup returns the order to `pending` and reruns the idempotent planner. Existing stage insertions/resets/preservation refs are discovered by deterministic keys, duplicate stages are not inserted, partial migration never marks the order complete, and no delivery-record write can be half-owned by migration because migration never writes record content.

Durable migration inputs must name the order, source record path and commit, source PR/revision metadata, each migrated field, durable evidence references, actor/control path, reason, and timestamp. Durable sources are committed records, target-repository branches/PRs/CI objects, committed fixtures, and backlog issue metadata. Transcripts, ephemeral events, `stage_message`, shell output caches, and unsupported claims are denied. The validated input is copied into the repair stage's durable stage metadata; the repair writer must copy the provenance into the record when it commits the backfill.

Legacy-order rules:

- A legacy stage that has never started remains in place. Migration only classifies it, upgrades its writer instructions, and marks migration complete after any required earlier-stage evidence action.
- An in-flight legacy writer is never concurrent with migration. While it is running/adopted, migration remains pending and completion is non-advanceable. After the writer exits, migration captures and preserves any committed locator/negative evidence, terminalizes that unfinished attempt as cancelled with reason `schema_migration`, resets the stage to pending with schema-v1 writer instructions, and redispatches it. Migration does not trust partial in-flight output merely because the process exited; honest work can be rerun from the durable issue/target-repository inputs. The cancelled attempt and preservation ref remain audit history.
- For an active legacy order at `quality`, migration first handles the already completed implementation stage without rewriting its canonical history. If committed implementation/provenance facts can be backfilled from durable inputs, migration validates those inputs and inserts an implementation repair stage immediately after the most recent implementation stage and before quality, with `BackfillInput` instructing that stage to make the provenance commit. If durable inputs are insufficient, migration inserts implementation repair/rework at the same position with reconstruction instructions. The quality stage itself is then either pending (if never started) or reset as an in-flight migration-cancelled attempt as above.
- For an active legacy order at `reflect`, migration does not rewrite the completed legacy quality stage. If the committed record and durable inputs are sufficient to migrate quality evidence honestly, migration inserts a quality retry carrying validated backfill inputs so the retry can convert/validate that evidence as a new audited attempt. If they are insufficient, migration inserts a pending quality retry immediately after the most recent quality stage and before `reflect` to rerun quality. If `reflect` had started, its unfinished attempt is migration-cancelled and reset to pending after that quality retry.
- Blocked or rejected legacy evidence remains negative evidence. Migration preserves its refs/locators and never rewrites it as success. When a later honest retry succeeds, the prior outcome remains in implementation/quality history and preservation refs.
- Completed historical stage state remains unchanged and migration never rewrites merged Git history. A migration backfill is always a new commit made by an evidence-owning repair/retry stage with provenance; it is not an edit of an old commit or a retroactive change to completed canonical stage state. Fully completed historical orders are outside active-order migration and are not re-reviewed solely to add frontmatter.

## Repair ownership matrix

| Field or failure | Initial writer | Repair owner | Explicitly not allowed |
| --- | --- | --- | --- |
| implementation identity, status, verification | `factory-issue` / implementation rework stage | implementation repair/rework stage | quality rewriting implementation claims |
| external provenance | `factory-issue` / implementation rework stage | implementation repair/rework stage | quality inventing source provenance |
| quality verdict/review metadata | quality stage | quality retry/repair stage | implementation changing reviewer verdict |
| schema syntax/version/order identity | original section owner when identifiable; otherwise migration/repair control stage | same owner | reflect or scheduler editing evidence content |
| migration backfill | implementation repair or quality retry stage using validated durable inputs supplied by migration | same evidence-owning repair/retry stage; migration only validates/supplies inputs and positions the stage | transcript or `stage_message` backfill, or migration writing evidence directly |

## Event ordering and crash durability

The plan adds one loop audit event type, `factory.delivery_gate_denied`, carrying order, stage, record locator, denial class, and ordered validation/resolution issue codes. Denial classes are `validation_failure` for malformed/stale/missing evidence, `unverified` for resolver or locator unavailability, and `control_required` for schema-valid implementation `blocked`, quality `reject`, or quality `blocked`. The event is diagnostic; canonical state changes still occur through ingest events.

Required ordered sequences:

| Case | Required ordering |
| --- | --- |
| blocking `stage_message` | read blocking `stage_message` -> scheduler notification best effort -> ingest `stage_review_parked` with locator/reason; no ingest `stage_completed`, no merge, no ingest `merge_completed`, no authorization, no loop completion |
| pre-merge validation failure | loop `factory.delivery_gate_denied` with `validation_failure` -> ingest `stage_review_parked` with locator/repair reason; no ingest `stage_completed`, no merge enqueue/invocation, no ingest `merge_completed`, no authorization, no loop completion |
| pre-merge schema-valid negative outcome | loop `factory.delivery_gate_denied` with `control_required` -> ingest `stage_review_parked` with negative-outcome locator; no merge or completion |
| merge failure after validation passed | ingest `stage_completed` (`mergeable: true`) -> physical merge failure -> ingest `merge_failed` -> ingest `stage_review_parked` for conflict review or ingest `stage_failed` for terminal failure; no ingest `merge_completed`, no authorization, no loop completion |
| stale/ambiguous source head at merge boundary | ingest `stage_completed` (`mergeable: true`) -> merge-boundary recheck mismatch -> loop `factory.delivery_gate_denied` -> ingest `stage_review_parked`; no merge invocation, no ingest `merge_completed`, no authorization, no loop completion |
| queued/direct merge success fact | ingest `stage_completed` (`mergeable: true`) -> physical merge success -> ingest `merge_completed` with integration ref/head/locator; canonical stage is `merged`, not completed |
| post-merge resolver unavailability | ingest `merge_completed` -> loop `factory.delivery_gate_denied` with `unverified`; canonical stage remains `merged`, no park approval requirement, no authorization, no loop completion; later retry starts a fresh validation attempt |
| post-merge validation/control denial | ingest `merge_completed` -> loop `factory.delivery_gate_denied` -> ingest `stage_review_parked` with merged locator; no authorization or loop completion |
| post-merge allow | ingest `merge_completed` -> ingest `stage_completion_authorized` -> canonical stage completion/advancement -> loop `stage.completed`; if final, loop `order.completed` then backlog `done` |
| pre-merge/non-mergeable resolver unavailability | loop `factory.delivery_gate_denied` with `unverified` -> ingest `stage_review_parked` with reason `evidence_resolution_unverified` -> later fresh revalidation; no ingest `stage_completed`, no merge, no authorization, no loop completion while unverified |
| non-mergeable validation/control denial | loop `factory.delivery_gate_denied` -> ingest `stage_review_parked` with locator and validation/control reason; no ingest `stage_completed`, no loop completion |
| non-mergeable final advancement | ingest `stage_completed` (`mergeable: false`) -> loop `stage.completed` -> loop `order.completed` when final |
| denied pending-review approval | control validation denial -> control ack error plus loop `factory.delivery_gate_denied`; no ingest `stage_review_approved`, no ingest `stage_completed`, no merge enqueue/invocation, no authorization, no loop completion; pending review remains |
| allowed pending-review approval | validation allow -> ingest `stage_review_approved` -> ingest `stage_completed` -> merge/non-merge sequence above |
| rejection | capture/copy locator and preserve negative evidence -> ingest `stage_review_rejected` with actor/reason -> preservation-safe cleanup; no approval, completion, merge, or backlog `done` |
| request changes | capture/copy locator and preserve negative evidence -> ingest `stage_review_changes_requested` with actor/reason -> preservation-safe cleanup; no completion or backlog `done` |
| denied control advancement | validation denial -> control ack error plus audit event; no session kill, no locator destruction, no ingest `stage_completed`, no canonical advancement |
| allowed control advancement | capture and validate locator -> create/verify evidence preservation ref -> kill active session -> ingest `stage_completed` using the snapshotted locator -> canonical completion -> loop projection |
| denied repair/retry/abort disposition | control validation denial -> control ack error plus audit event; no kill, no evidence-terminalizing event, no pipeline mutation, no cleanup, no completion |
| allowed repair/retry disposition | validate actor/reason/mode -> capture locator/preserve negative evidence -> ingest `stage_repair_planned` atomically terminalizes/resets/inserts the planned stage mutation -> legacy projection mirror -> control ack; no evidence verdict is mutated |
| abort-order | validate actor/reason/state -> capture locator/preserve negative evidence -> kill only when safe -> ingest `stage_failed` with actor/reason/locator -> preservation-safe cleanup; current stage failed, downstream pending unchanged, order failed, no loop completion/backlog `done` |
| close-incomplete | validate actor/reason -> capture locator/preservation ref -> kill only when safe -> ingest `order_closed_incomplete` -> preservation-safe cleanup; no completion events or backlog `done` |

Tests assert ordered sequences and terminal canonical state, not just presence or absence. Because canonical ingest events and loop lifecycle events use separate streams, ordered-event tests must use an in-process ordered emission harness rather than comparing unrelated sequence numbers.

Crash durability matrix:

| Crash point | Durable fact after restart | Required recovery |
| --- | --- | --- |
| before ingest `stage_completed` | stage is still running/pending; no merge or completion fact | reset/adopt session normally; revalidate before any new completion attempt |
| after ingest `stage_completed`, before merge side effect | canonical `merging` plus pre-merge locator | validate locator again, then requeue or fail merge; no completion |
| during/after physical merge but before ingest `merge_completed` | canonical `merging`; git may or may not contain the merge | reconcile branch/mainline; emit `merge_failed` for no landed merge, or capture/prove the landed integration head and emit `merge_completed`; never authorize without post-merge validation |
| after ingest `merge_completed`, before validation | canonical `merged` with integration ref/head/locator | rerun post-merge gate; no need to guess whether merge landed |
| after audit denial but before park/retry canonical event | canonical `merged` or pre-merge state remains; audit event may be missing because it is diagnostic | revalidate and re-emit denial or allow; absence of audit is not failure |
| after ingest `stage_review_parked` | stage `review` with copied locator | approval/rejection/request-changes/repair paths revalidate and preserve evidence; `evidence_resolution_unverified` reviews are retried automatically |
| after ingest `stage_review_approved`, before ingest `stage_completed` | stage `review` plus approved pending-review metadata/locator | recovery revalidates fresh evidence and either emits the completion event or denies; approval alone never completes or strands the stage |
| after ingest `stage_failed` for abort | current stage failed and order failed; locator/preservation metadata durable | cleanup may proceed only under preservation rules; explicit requeue/repair is required for future work |
| after ingest `stage_repair_planned` | retry/reset/insertion and any review terminalization are durable as one canonical transition | projection mirror may be replayed; do not duplicate the deterministic repair plan or rewrite evidence history |
| after ingest `stage_completion_authorized` | canonical stage/order completion is durable | gate recovery must not re-deny or mutate history; loop projection side effects follow existing completion recovery semantics |
| after ingest `order_closed_incomplete` | order cancelled with unfinished stages cancelled and locator/preservation metadata durable | cleanup may proceed only under preservation rules; never emit completion/backlog done |

Events emitted before a crash or before an earlier transition attempt are historical context. Ordered-event assertions start at the current validation/merge attempt and must still prove no new successful loop completion after a denial.

## Design choices

Three completion architectures were considered:

1. **Chosen: split merge fact from completion authorization.** `merge_completed` records a durable merge fact and `stage_completion_authorized` records the policy-allowed completion. This fixes the root reducer contradiction while preserving crash recovery and allowing post-merge resolver freshness checks.
2. **Binding pre-merge validation only.** This is smaller, but cannot respond to target PR movement or resolver unavailability after the merge and cannot prove the exact validated blob landed. It also leaves ambiguous what a crash after physical merge means.
3. **Post-merge validation inside `advanceAndPersist` without reducer changes.** Rejected: canonical `merge_completed` already completes the stage/order, so suppressing later loop events would corrupt restart state and hide completion rather than prevent it.

Three record-contract approaches were previously considered; the chosen one remains versioned YAML frontmatter in the current Markdown record because it keeps one durable file, uses the YAML library already in Noodle, preserves the readable narrative, and gives the runtime a strict boundary. A JSON sidecar can disagree with Markdown, and heading/prompt-only validation cannot enforce typed state.

## Constraints and principles

- Keep validation at boundaries and keep schema/policy logic pure. Apply [[principles/boundary-discipline]] and [[principles/encode-lessons-in-structure]].
- Treat merge facts, evidence authorization, and projections as separate durable facts rather than patching late validation onto completion. Apply [[principles/foundational-thinking]] and [[principles/redesign-from-first-principles]].
- Serialize migration, writer, merge, and control mutations structurally. Apply [[principles/serialize-shared-state-mutations]] and [[principles/make-operations-idempotent]].
- Migrate active callers before enforcement rather than preserving legacy fallbacks. Apply [[principles/migrate-callers-then-delete-legacy-apis]].
- Preserve legitimate retry/recovery paths without blocking forever on a human. Apply [[principles/outcome-oriented-execution]] and [[principles/never-block-on-the-human]].
- Prefer the small canonical record over a parallel artifact system. Apply [[principles/subtract-before-you-add]] and compare alternatives per [[principles/exhaust-the-design-space]].
- Prove denial and crash behavior with ordered real-state tests, not compile-only claims. Apply [[principles/prove-it-works]].
- Noodle already depends on `gopkg.in/yaml.v3`. Preserve Windows path behavior and avoid assuming a Unix-only shell.

## Applicable skills

Implementers should use `go-best-practices` and `testing` for the Go gate and test work, `skill-creator` for changes to the `factory-issue` and `quality` skills, and `quality` to review the completed implementation. Use `plan` only if the accepted scope changes enough to require replanning.

## Phases

1. [[plans/01-factory-delivery-evidence/phase-00-canonical-completion]]
2. [[plans/01-factory-delivery-evidence/phase-01-record-contract]]
3. [[plans/01-factory-delivery-evidence/phase-02-stage-writers]]
4. [[plans/01-factory-delivery-evidence/phase-03-stage-policy]]
5. [[plans/01-factory-delivery-evidence/phase-04-resolution-boundary]]
6. [[plans/01-factory-delivery-evidence/phase-05-validation-command]]
7. [[plans/01-factory-delivery-evidence/phase-06-record-locator]]
8. [[plans/01-factory-delivery-evidence/phase-07-migration-backfill]]
9. [[plans/01-factory-delivery-evidence/phase-08-normal-completion-gate]]
10. [[plans/01-factory-delivery-evidence/phase-09-control-path-gate]]
11. [[plans/01-factory-delivery-evidence/phase-10-recovery-gate]]
12. [[plans/01-factory-delivery-evidence/phase-11-rollout-and-end-to-end-proof]]

Phase 0 establishes the canonical merge/authorization split that all later gates depend on. Phase 1 establishes the pure contract. Phases 2 and 3 depend on phase 1 and may proceed in parallel because they touch disjoint areas. Phase 4 depends on phase 1. Phase 5 depends on phases 1 and 4 for its narrow writer-worktree composition. Phase 6 depends on phases 0-4 and supplies the general runtime locator used by enforcement. Phase 7 depends on phase 6 and must complete before enforcement. Phase 8 depends on phases 0-7. Phases 9 and 10 depend on phase 8 and may proceed independently. Phase 11 depends on all prior phases.

## Acceptance criteria

- A factory implementation milestone cannot count as delivered without a committed schema-v1 record containing delivery, verification, and explicit external-provenance applicability data.
- A pre-PR blocked implementation can be recorded honestly without branch, PR URL, or target head; those fields are required only for delivered work or when they genuinely exist for blocked work. Empty strings, nulls, and sentinel URLs fail schema validation.
- Applicable external claims require their source and scope fields; not-applicable claims require a rationale and cannot carry a contradictory claim list.
- The pure schema validator and pure transition policy perform no I/O. Repository/locator reads, external resolution, CLI composition, and runtime enforcement are separately owned surfaces.
- Stage classification table tests cover initial implementation, repeated implementation, implementation repair/rework, initial quality, quality retry, reflect, recovery, scheduler decision, unknown keys, missing classes, and mismatched task/skill names. Unknown or misnamed factory stages fail closed; ordinary non-factory orders remain out of scope.
- Canonical reducer tests prove ingest `merge_completed` records only a merge fact and leaves the stage `merged`; only ingest `stage_completion_authorized` completes/advances it. Reducer logic performs no policy or external I/O.
- A denied pre-merge validation attempt emits no ingest `stage_completed`, starts no merge/enqueues no merge request, emits no ingest `merge_completed` or authorization, emits no loop completion, and leaves the stage in the specified park/retry state.
- Resolver unavailability after a landed merge leaves canonical state `merged`, emits only the `unverified` audit diagnostic, retries fresh later, and never emits authorization, loop `stage.completed`, loop `order.completed`, or backlog `done` while unavailable.
- External resolution unavailability is distinct from malformed evidence, rejection, and success in every path.
- Record-location integration tests cover active local worktree, remote sync branch, pending-review metadata, already-merged branch-present, already-merged branch-missing, control-advance-after-kill, retained branch, deleted/missing branch, ambiguous candidates, branch-head versus writer-recorded commit, rebased merged record commit, merge head capture, and containment proof.
- Ambiguous locators fail closed with ordered state assertions: no merge fact is invented, no authorization occurs, the original locator/pending state remains, and the diagnostic identifies ambiguity.
- State-machine table tests cover implementation retry, quality retry after permitted temporary `blocked`, implementation repair before quality after `missing_implementation_evidence`, required rework after `reject`, inserted recovery/decision stages, stale quality after implementation rework, and denial of `reflect` or final completion before a current `accept`.
- Implementation `blocked`, quality `blocked`, and quality `reject` each have retry/rework/abort/park/escalation/close-incomplete control behavior; none creates evidence bypass or marks the backlog item done.
- Denied pending-review approval produces a control error/audit denial and ordered assertions that ingest `stage_review_approved`, ingest `stage_completed`, merge enqueue/invocation, ingest `merge_completed`, authorization, and loop completion are all absent; pending review remains intact.
- Denied control advancement produces a control error/audit denial and ordered assertions that the active session was not killed, no locator was destroyed, no ingest `stage_completed` was emitted, and canonical stage/order state did not advance.
- Rejection, request-changes, and close-incomplete preserve negative-evidence refs before any destructive cleanup. Close-incomplete leaves completed stages untouched, cancels unfinished stages, marks the order cancelled, emits no loop `order.completed`, does not call backlog `done`, and preserves `refs/noodle/factory-evidence/...` through cleanup/GC.
- Migration tests prove active legacy orders at `factory-issue`, `quality`, and `reflect`, one untouched completed historical record, durable backfill success, transcript backfill denial, preservation of legacy blocked/reject outcomes, and no rewrite of completed history.
- Migration/writer concurrency tests prove a running or adopted legacy writer is never concurrent with migration mutation: migration remains pending while the writer is active, completion cannot advance before migration, dispatch is blocked with `factory_delivery_migration`, migration performs no direct record write or pipeline mutation while the writer owns the lineage, only the serialized loop reconciler can transition migration state, and restart after an in-progress crash is idempotent.
- Normal completion, manual control, pending-review approval, merge queue/direct merge, close-incomplete, and crash-recovery paths enforce the same result.
- Missing, malformed, stale, unavailable, ambiguous, and legacy-only evidence fails closed with an actionable diagnostic and causes no new merge, successful loop `stage.completed`, loop `order.completed`, or backlog completion. A merge already complete before crash recovery is preserved as a merge fact, but recovery cannot authorize advancement without valid evidence.
- Event tests assert the exact ordered sequences for validation failure, merge failure, queued merge success/fact, post-merge denial/authorization, final advancement, approval/rejection/request-changes, control advancement, blocking `stage_message`, and close-incomplete defined above.
- Unrelated task pipelines and ordinary `stage_message` behavior remain unchanged.
- Tests exercise both allowed and denied paths end to end, including no successful loop `stage.completed`, loop `order.completed`, or backlog `done` on rejection or blocked evidence.

## Verification

For implementation, run focused package and loop tests first, then from `noodle/` run `go test ./...`, `go vet ./...`, `pnpm check`, and `pnpm build`. Integration tests must exercise a real temporary factory worktree and committed record, not just a parser fixture. Resolver tests must be hermetic fakes. Reducer/event tests must assert canonical state and event order across crash boundaries. Also verify that a non-factory order still advances under its existing `stage_message` rules.

## Design review status

This revision addresses the preserved adversarial reject findings by replacing late revalidation with the canonical merge/authorization split, assigning migration/control runtime ownership, defining exact stage classification, making blocked schema fields conditional, specifying locator persistence and read semantics, splitting validation ownership, expanding event/crash ordering, adding explicit negative-path acceptance criteria, and typing quality blocker classification. A fresh cross-model adversarial review should run after this revision and before implementation.
