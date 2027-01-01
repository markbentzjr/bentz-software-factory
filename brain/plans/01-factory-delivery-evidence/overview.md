---
id: 01-factory-delivery-evidence
created: 2027-01-01
status: active
---

# Factory delivery evidence gate

## Context

The `factory-issue` stage writes a Markdown delivery record, then the `quality` stage appends its review and emits a `stage_message`. Noodle currently advances from stage completion without checking that the record contains either contribution. A later `reflect` stage may not have the earlier conversation, and `stage_message` is session-scoped. The durable audit record must become the source of truth and advancement must validate it.

This fourth revision keeps the evidence-state-machine direction and closes the runtime holes from the third adversarial review. Canonical state owns order topology, one serialized mutation executor owns canonical changes with durable applied-mutation evidence, immutable stage and attempt identity replaces positional identity, admission boundaries classify factory stages before enforcement, an explicit writer-exited lifecycle precedes completion, locator capture precedes every minimized reference, merged/retry states block downstream dispatch, and merge workers hand structured facts back to that owner. The two accepted design decisions remain intact: merge fact and completion authorization are separate canonical facts, and blocked evidence uses honest conditional branch/PR/head fields rather than sentinels.

## Scope

Included:

- Define and validate a versioned, machine-readable contract in the existing `factory/deliveries/<order-id>.md` file.
- Require implementation evidence and an explicit external-provenance applicability decision before an implementation milestone can count as delivered.
- Require a durable quality outcome before the quality milestone can count as reviewed; only a current `accept` authorizes `reflect` or final completion.
- Establish the serialized canonical mutation owner, versioned snapshot crash basis, canonical-authoritative topology projection, immutable stage/attempt identity, and structured merge-worker fact handoff before any repair or migration insertion exists.
- Classify and validate factory stages at the real admission boundaries before enforcement: scheduler output promotion, control enqueue/edit/add-stage, and repair/migration topology construction.
- Split merge facts from completion authorization in canonical state so post-merge validation happens before canonical completion, not after it.
- Apply the same gate to normal completion, manual advancement, pending-review approval, merge completion, close-incomplete, and crash recovery.
- Define resolver, capture-before-decision record-locator persistence, migration ownership, repair ownership, blocked/rejected outcomes, control exits, retry backoff, writer-exited lifecycle, dispatch blocking, topology amendment/replacement, projection compatibility, durable applied-mutation evidence, pending-review ownership, and exact event ordering.
- Fail closed for factory orders with absent, malformed, stale, unavailable, ambiguous, unclassified, or incomplete records.

Explicitly excluded:

- Persisting screenshots, probe logs, and other temporary artifacts. That is backlog item 2. This plan requires durable references for gate-critical claims but does not add an artifact store.
- Changing quality-review judgment criteria, GitHub merge policy, or the meaning of `stage_message` for non-factory orders.
- Retroactively inventing evidence or review outcomes for completed historical deliveries.
- A general backlog-completion outbox, a general artifact store, or a general event-sourcing rewrite. Crash durability is defined only for canonical order/evidence mutations needed by this gate.
- Any production implementation in this planning PR.

## Durable record contract

Keep one Markdown file as the canonical record. Add strict YAML frontmatter under a versioned `factory_delivery` key; keep detailed review notes in the existing Markdown sections. Do not create a second authoritative sidecar.

Always required implementation identity fields:

- `schema_version: 1` and matching `order_id`.
- `implementation.stage_id` and `implementation.attempt_id` matching the immutable identity supplied by dispatch for the implementation evidence attempt. Repair/rework history preserves the prior attempt identity.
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

- All implementation and provenance fields above remain required when quality runs.
- `quality_review.current.stage_id` and `quality_review.current.attempt_id` are the immutable Noodle identities supplied by dispatch, not writer-invented values.
- `quality_review.current.verdict` is `accept`, `reject`, or `blocked`.
- Reviewer identity, review date, `reviewed_head`, evidence summary, and a durable review-notes section are required for every verdict.
- `reject` requires substantive findings tied to the reviewed head.
- `blocked` requires `quality_review.current.blocker.class` as `temporary_external_unavailable`, `verification_unavailable`, `missing_implementation_evidence`, `stale_implementation_evidence`, or `other`, plus a basis and next action. Only `temporary_external_unavailable` and `verification_unavailable` can legalize direct quality retry.
- `quality_review.history` is append-only. Retry moves the prior current attempt into history rather than editing it.

No override key or override-like field is valid anywhere in schema v1. Unknown keys fail validation.

## Validation ownership boundaries

Validation is split so pure logic remains pure and boundary code stays thin:

1. **Pure schema validation** in `noodle/factorydelivery/record.go`. Input is Markdown bytes and expected order identity. Output is a typed record plus ordered field issues. It performs no filesystem, git, network, GitHub, or resolver I/O.
2. **Locator and committed-content validation** in `noodle/factorydelivery/locate.go`. Input is a typed locator or writer worktree coordinates. Output is committed Markdown bytes, exact commit/blob identity, containment proof, or typed `record_unavailable`/`ambiguous` failure.
3. **External resolver validation** in `noodle/factorydelivery/resolve.go` and `github_resolver.go`. Input is the typed record plus target repository/PR/evidence references. Output is a fresh `ResolutionSnapshot` or typed resolver failure.
4. **Pure transition policy** in `noodle/factorydelivery/policy.go`. Input is stage classification/history, current transition, typed record, locator status, and resolution snapshot. Output is `allow`, `repair_required`, `park_for_decision`, or `unverified`, plus ordered issues. It performs no I/O and never calls the resolver itself.

Policy-to-denial mapping is exact: `repair_required` maps to diagnostic class `validation_failure`, `park_for_decision` maps to `control_required`, and `unverified` maps to `unverified`. `allow` is the only result that can emit a completion/merge event.

The composed validation helper lives in `noodle/factorydelivery/validation.go`. It wires schema, locator, resolver, and policy results together but does not make the pure validator boundary-aware. The writer-facing command is implemented in `noodle/cmd_factory_delivery.go` and registered from `noodle/root.go` as `noodle factory-delivery validate <order-id> --stage-id <id> --attempt-id <id>`. Dispatch supplies both values in the prompt and in `NOODLE_STAGE_ID`/`NOODLE_ATTEMPT_ID`. The command validates the committed worktree head, reports schema/locator/external resolution problems with nonzero exit status, and writes no canonical runtime state. A schema-valid implementation `blocked` or quality `reject`/`blocked` record may exit zero because it is well-formed negative evidence; the runtime policy, not the writer CLI, decides that it cannot advance. The runtime still revalidates independently; writer success is not self-certification.

`--stage-index` is not part of the schema-v1 writer contract. It may exist only as a hidden compatibility input for a pre-migration legacy writer, and the runtime must resolve it to the current immutable identity before validation. New dispatch never relies on it.

Network or GitHub unavailability is not malformed evidence and not a quality rejection. It is `unverified`: the transition is not allowed, the stage enters machine-owned evidence retry with bounded backoff, and every retry revalidates against a fresh snapshot. A snapshot may be used only within the transition attempt that produced it; it is not durable proof of a later head.

Hermetic tests use fake locators and resolvers. Required cases are current head, stale head, missing reference, inaccessible reference, unsupported reference, per-reference unverified, resolver network failure, ambiguous locator, and proof that pure schema/policy tests perform no I/O.

## Serialized mutation ownership and crash durability

The single mutation owner is a new `CanonicalMutationExecutor` in `noodle/loop/canonical_mutation.go`. It is the only loop component allowed to reduce canonical events, mutate `l.canonical`, persist the canonical snapshot, mutate migration/control topology, and regenerate the orders/state projections. It is mutex-serialized so even accidental cross-goroutine calls cannot interleave reducer application and checkpointing. Background workers do not call it. They return facts to the main loop, and the main loop calls the executor.

The durable snapshot gains an append-only `AppliedMutationRegistry`. Each entry keys a deterministic mutation ID to the mutation type, canonical event ID, payload digest, actor/reason when present, and applied time. The registry is written in the same atomic snapshot as the state transition it records. This is the durable applied-mutation evidence for every canonical mutation class; the plan does not rely on memory-only ingest indexes, effect presence, or unproven natural convergence. A retry with the same mutation ID and payload digest returns a caller-visible `duplicate_applied` result without reducing again. The same ID with a different payload digest is a typed conflict and fails closed.

The executor owns this exact apply sequence:

1. Validate the mutation envelope, event type, immutable order/stage/attempt identity, actor/reason requirements, deterministic mutation ID, and payload digest at the loop boundary.
2. Take the executor mutex.
3. Check the durable `AppliedMutationRegistry` before reducing. Return `duplicate_applied` for an exact retry or a conflict for payload mismatch.
4. Reduce the event against a clone of the current canonical snapshot in memory. Do not mutate `l.canonical` yet.
5. Write the resulting versioned canonical snapshot, effect ledger, and new applied-mutation registry entry with `reducer.WriteSnapshotAtomic`.
6. Only after that write succeeds, swap `l.canonical` to the reduced state. Effect completion marks are later executor mutations; an effect left pending after restart is safe to replay because side-effect owners must be idempotent. Evidence validation truth never depends on effect completion.
7. Regenerate the complete external orders/state projection from canonical state. Projection failure does not roll back canonical state; canonical remains authoritative and the next loop cycle rewrites the projection before dispatch.
8. Release the mutex, then return a typed applied/duplicate/conflict result to the caller. Side-effect acknowledgement happens only after this result is known.

No general event journal is added. The crash-durability basis is the versioned atomic canonical snapshot, the applied-mutation registry in that snapshot, the effect ledger, deterministic mutation IDs, typed migration/topology nodes, and durable Git refs. Plan text and tests must not claim that an internal event stream proves whether a transition landed. If the snapshot write fails or the process crashes before it completes, the mutation did not happen and the caller can retry. If it succeeds, restart sees both the transition and its applied-mutation entry even if a later projection, acknowledgement, or side effect was lost.

Externally retryable mutations carry deterministic idempotency keys. Schedule promotion uses the proposal digest plus order ID. Control commands use their command ID. Repair uses a deterministic repair plan ID. Migration uses a deterministic migration plan ID. Topology mutations also carry pre-minted stage IDs, so retried insertion converges instead of duplicating stages.

`emitEvent` may no longer log and suppress canonical mutation failure. Canonical callers either use the checked executor result and handle it, or the compile-time ownership migration removes the unchecked canonical wrapper. Loop diagnostic/lifecycle emission may remain a separate best-effort path only when it cannot reduce canonical events or mutate canonical state. The initial ownership migration must enumerate and move every direct canonical writer, including stale-dispatch reconciliation, pending-review reconciliation, schedule recovery/bootstrap, completion cleanup and failure metadata writes, order promotion/amendment/replacement, legacy reverse-sync remnants, control review/scheduler/order mutations, merge reconciliation, and startup checkpoint synthesis. Legitimate exceptions are read-only bootstrap import when no canonical snapshot exists and explicit disaster recovery; both immediately produce one executor-owned canonical import mutation. Tests or architecture checks fail if production code calls `reducer.Reduce`, writes the canonical snapshot, or assigns `l.canonical` outside the executor and those bootstrap boundaries.

`writeOrdersState` and reverse canonical reconstruction are not mutation mechanisms after the topology migration phase. `orders.json` becomes an output projection. Legacy `orders.json` is read only during initial canonical bootstrap or explicit disaster recovery. Runtime mutations never use it as a second source of truth.

The writer migration has explicit phase ownership rather than a partial executor wrapper: phase 0 owns the executor and existing emit path; phase 3 owns promotion, amendment, replacement, bootstrap import, and reverse-sync deletion; phase 12 owns completion and merge-cycle mutations; phase 13 owns control and pending-review mutations; phase 14 owns stale-dispatch, schedule-recovery, reconciliation, cleanup, and failure-metadata mutations. Production enforcement cannot enable until those ownership migrations are complete and the static boundary check passes. There is no intentional direct-writer compatibility path after that point.

The physical worktree merge lock remains separate. It serializes Git merge operations. It does not serialize canonical state. Canonical facts cross the worker boundary only through structured merge results.

## Immutable stage/attempt identity and canonical topology authority

Canonical identity is immutable and independent of array position:

- `StageNode.StageID` is a lowercase Git-safe opaque ID minted as `st-` plus the first 16 hex characters of SHA-256 over `order-id`, `mutation-id`, and the stage's ordinal within that mutation. Legacy bootstrap uses mutation ID `legacy-bootstrap` and the original array ordinal, so disaster recovery can deterministically reconstruct the same IDs. Once minted, the ID never changes and its text has no positional meaning.
- `AttemptNode.AttemptID` is `at-` plus the first 16 hex characters of SHA-256 over `stage-id` and the per-stage attempt sequence. The current positional `dispatchAttemptID(order, index, retry)` form is removed from canonical identity. Attempt sequence is per stage, not per array position.
- `StageIndex` remains only the current ordering/display position. Reducers, dispatch, pending review, merge recovery, control commands, validation, locators, migration, and preservation refs resolve stages by `stage_id`, and evidence attempts by `attempt_id`.
- Existing external controls that only know an index may use it as a compatibility input. The control boundary immediately resolves it to the current `stage_id` inside the mutation executor. Canonical events never carry index as identity.
- Preservation refs use `refs/noodle/factory-evidence/<order-id>/<stage-id>/<attempt-id>/<preserved-commit>`. They never encode mutable positions.

Canonical topology is authoritative. `canonical_checkpoint.go` may synthesize or import legacy state only when no canonical snapshot exists. After bootstrap, `syncCanonicalOrderFromLegacyAt` and `writeOrdersState`-driven reverse synchronization are removed as live mutation paths. Runtime admission, amendment, dispatch, pending-review, migration, control, and recovery planners read canonical state directly. `orders.json` is strictly a derived external projection and scheduler-facing view; it is never an operational input to canonical mutation planning while a canonical snapshot exists.

The external projection remains strictly legacy-wire-compatible instead of writing canonical-only statuses into the existing `orderx` schema. `projection.Project` maps canonical lifecycle states into the existing external enum: `pending` stays `pending`; `dispatching`, `running`, `writer_exited`, and `review` project as `active`; `merging` and canonical `merged` project as `merging` whether or not they carry retry metadata; terminal states keep their existing names. Evidence retry does not override the underlying lifecycle mapping: pre-merge retry on `writer_exited` projects as `active`, while post-merge retry on `merged` projects as `merging`. Correlation metadata is additive inside the already-extensible stage `extra` object: `noodle_stage_id`, `noodle_attempt_id`, `canonical_stage_status`, `factory_stage_class`, topology version, and migration/evidence-retry markers. Because the compact scheduler format already permits `extra`, explicit classification uses `extra.factory_stage_class`; no unknown top-level compact keys are introduced. External observers may use the metadata, but canonical consumers never depend on the projected mapping. This chooses the legacy-compatible projection option rather than a simultaneous `orders.json` schema migration.

`prepareOrdersForCycle` is split conceptually into canonical-runtime preparation and legacy projection rendering. Canonical state drives requeue, retry, normalization, dedup/amendment comparison, dispatch eligibility, migration, and control. The regenerated legacy projection may be rendered into the scheduler prompt because the scheduler is an external wire consumer, but the scheduler's response is only an admission proposal and is revalidated against canonical topology. If `orders.json` is missing or corrupt while canonical state exists, the loop regenerates it from canonical state; it does not treat the file as corrupt scheduler state or enter the schedule-repair bootstrap path.

Dispatch uses canonical candidates keyed by `stage_id`. `cookHandle`, `PendingReviewNode`, `MergeRecoveryNode`, `MergeRequest`, `MergeResult`, control payloads, completion events, and recovery metadata carry `stage_id` and `attempt_id`. Numeric indices may still be logged for humans, but a mismatch never changes the authoritative lookup. Canonical `writer_exited` and `merged` are busy states in `StageLifecycleStatus.IsBusy`, and the real planner in `internal/dispatch/dispatch.go` therefore blocks the whole order while either exists. A stage carrying an evidence-retry node is also order-blocking even if a future status is added. No downstream pending stage may dispatch before `stage_completion_authorized` or a legal terminal/park disposition.

Scheduler promotion has two explicit canonical topology mutations before reverse sync is deleted:

- `order_topology_amended` handles an active-order amendment. Admission compares the incoming proposal with canonical topology, not with `orders.json`. Every retained existing stage must correlate by `noodle_stage_id` in `extra`. The mutation carries the expected topology version, pre-minted IDs for added pending stages, class metadata, and the exact pending-suffix addition/removal/reorder/update operations. Completed/failed/cancelled history and any busy stage (`dispatching`, `running`, `writer_exited`, `merging`, `merged`, or `review`) are immutable for scheduler amendment. A proposal that omits, redefines, reclassifies, or reorders one of those stages is rejected as invalid scheduler output; it never implicitly cancels a writer or drops the stage. Legacy `cancelSupersededActiveCooks` shape comparison is removed as a side effect of admission; only an explicit validated control repair/abort mutation may kill or supersede a busy writer. Changing a busy stage requires that explicit control repair/abort path.
- `order_topology_replaced` handles replacement of a terminal failed order. It is legal only when no live/adopted writer, merge, pending review, migration node, or evidence-retry node remains. The executor atomically retires the old terminal topology into canonical replacement history, installs the replacement topology with fresh pre-minted stage IDs and a new topology version, and records the replacement correlation. It never reuses old stage/attempt IDs and never rewrites negative-evidence history.

Canonical replacement history stores the retired terminal order node, its topology version, stage/attempt IDs, classification, merge/evidence references, failure/cancellation disposition, and retirement mutation ID under a replacement generation keyed independently from the active-order map. Scheduler replacement keeps the same external order ID because that is the admission correlation identity, but only the replacement generation occupies `State.Orders[order_id]`; retired generations live in replacement history and the active node links back to its predecessor generation. This is audit topology state, not a second live pipeline: dispatch, migration, and control operate only on the replacement node, while recovery and audit can still resolve old stage/attempt/evidence references. A replacement proposal for a non-terminal order is an amendment or rejection, never an overwrite.

Repair/migration insertion is illegal before this identity and topology foundation exists. When legal, insertion events carry explicit new stage IDs, target stage IDs, before/after neighbor IDs, expected topology version, classification, and the exact status mutations. Numeric insertion position is a planner detail, not durable identity. The reducer validates the expected topology version and applies the event atomically.

## Authoritative factory stage classification

A factory delivery order is an order whose initial stage is classified as implementation. Every factory stage has typed canonical `factory_stage_class` metadata. Legacy active orders may lack it only until migration classifies them. The classifier is deterministic and uses declared class, task/skill shape, and construction context; disagreement is invalid.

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

Admission-time rules:

1. `consumeOrdersNext` validates scheduler output after `orderx.ExpandCompactOrders` and before any promotion mutation. It may stamp `implementation`, `quality`, `reflect`, or `recovery` when the task/skill shape and position make the base intent unambiguous. It must reject a repeated evidence-shaped stage that lacks an explicit audit subclass, a declared class that conflicts with shape, or unknown factory metadata. Invalid scheduler output follows the existing `.bad` scheduler-repair path and is not admitted.
2. `controlEnqueue` and `controlEditItem` run the same validation before enqueue or mutation. A factory-shaped order that cannot be classified is rejected, not admitted as non-factory.
3. `controlAddStage`, `repair-stage`, and migration topology builders must supply explicit classes for implementation repair/rework, quality retry, scheduler decision, and repeated evidence stages. Shape inference never guesses those audit distinctions.
4. If an existing canonical/legacy order is factory-shaped but unclassified or contradictory, its classification state is `factory_unclassified`. Dispatch, evidence advancement, migration completion, and final completion are blocked with that reason. It is never treated as an ordinary ungated order.
5. Ordinary non-factory `execute -> quality -> reflect` orders remain out of scope because their initial stage is not implementation-classified.

Repeated `factory-issue` stages are legal implementation evidence stages when their audit class is explicit. `implementation_repair` and `implementation_rework` are audit distinctions, not separate evidence owners. Repeated quality stages are legal only under the quality state machine; `quality_retry` is the preferred audit label after a legal direct retry.

Legacy classification is exact and narrow: initial `factory-issue`+`factory-issue` maps to `implementation`, first `quality`+`quality` maps to `quality`, `reflect`+`reflect` maps to `reflect`, and `oops`+`oops` maps to `recovery`. Repeated evidence stages in legacy active orders require migration decision context. Any other key in a factory order, a missing class after migration, a mismatched task/skill pair, or a declared class inconsistent with its shape fails closed.

## Canonical completion architecture

The root architectural rule is that **merge facts and completion authorization are different canonical facts**. The reducer owns state transitions only; it must not call policy, git, GitHub, network, or the resolver. The loop owns policy evaluation and emits canonical events only at pre-completion points.

Canonical terms:

- Ingest `stage_writer_exited` means the writer process for an attempt is no longer running and no completion, merge, failure, or control decision has been made. It applies to successful and unsuccessful process exits; failure handling uses the same fact before any `stage_failed` mutation. It moves `running -> writer_exited`, marks the attempt as exited rather than completed, and records session/exit observation metadata. A repeated writer-exit fact for the same immutable attempt with the same observation payload is a reducer no-op success; a conflicting payload is a typed conflict. It is a lifecycle fact, not evidence approval. `writer_exited` is busy and order-blocking.
- Ingest `stage_record_locator_captured` stores one full immutable `RecordLocator` version without changing lifecycle state. The runtime must emit and durably apply this capture before any gate decision, park, retry, approval, close, or merge payload may carry the corresponding minimized `LocatorRef`. If no committed record exists, no locator is fabricated and later denial payloads carry no reference.
- Ingest `stage_completed` with `mergeable: true` means the validated stage execution may enter the merge lifecycle. It moves `writer_exited -> merging`, or an approved/parked `review -> merging` when review was the pre-merge gate disposition; it is not successful advancement.
- Ingest `merge_completed` means the factory integration branch actually advanced. It records the merge fact, integration ref, pre/post-merge heads, and full merged locator version, and moves the stage to canonical `merged` status. It must not mark the stage completed, advance the next stage, delete evidence metadata, or complete the order.
- Ingest `stage_completion_authorized` means the evidence gate allowed a merged stage to complete. Only this event transitions `merged -> completed`, activates the next pending stage, or completes the order in canonical state.
- Ingest `stage_completed` with `mergeable: false` remains the canonical completion event for validated non-mergeable stages, but the factory gate runs before it is emitted.
- Loop `stage.completed` and loop `order.completed` are downstream lifecycle projections emitted only after canonical completion. `advanceAndPersist` is a projection/side-effect owner, not a validation gate.

`writer_exited` is the canonical post-writer-exit/pre-completion state everywhere. Completion handling, migration, evidence retry, pending-review resume, stale-dispatch recovery, and control reconciliation must use that state rather than inferring lifecycle from process tables or treating a processless `running` stage as safe to reset. A process that is still alive or adopted remains `running`; a never-started or failed-launch dispatch may be reset as stale; a processless post-exit stage becomes `writer_exited` exactly once through the mutation executor.

Pre-completion integration points:

1. **Writer-exit fact.** In `handleCompletion`, once the writer result is observed and before `processStageMessage`, completion/merge disposition, or evidence policy, emit ingest `stage_writer_exited` through the mutation executor. If the writer-exit mutation fails, completion handling fails closed and no merge, park, retry, or cleanup decision is made.
2. **Canonical capture before decision.** After the writer-exit fact is durable, a factory evidence-bearing stage independently reads committed branch/sync content and emits ingest `stage_record_locator_captured` with the full pre-merge locator before policy evaluation. Non-factory and non-evidence-bearing stages skip record capture but still use the writer-exited lifecycle. Only then may any denial, retry, approval, blocking-message park, or completion event carry the minimized `LocatorRef`.
3. **Pre-merge gate.** With `writer_exited` and the capture durable, read the record at the captured head, resolve external state, and evaluate policy before emitting ingest `stage_completed` or enqueueing/merging. A denial emits the audit event and the specified retry/park path; it must not emit `stage_completed`, enqueue merge, invoke the merge operation, emit `merge_completed`, authorize completion, emit loop completion, or mark backlog done.
4. **Structured merge handoff.** `MergeRequest` carries order/stage/attempt identity and a locator reference. The worktree merge boundary returns a detailed `MergeOutcome` with integration ref, pre/post integration heads, source ref/head, and cleanup status before source refs can disappear. The merge worker may compute merged record commit/blob facts from Git but never mutates canonical state. `MergeResult` carries either that typed fact or typed failure/ambiguity back through the existing queue. `drainMergeResults` on the main loop passes the fact to the mutation executor, which emits `merge_completed` exactly once; a repeated identical merge fact for the same stage/attempt is a reducer no-op success, while a conflicting merge fact is a typed conflict.
5. **Post-merge pre-authorization gate.** After `merge_completed` is durable, the loop re-reads the exact merged record lineage, takes a fresh resolver snapshot, and evaluates policy before emitting ingest `stage_completion_authorized`. This gate lives in the shared merged-stage authorization path used by `drainMergeResults`, direct non-queue merge completion, pending-review approval, and reconciliation. It is not inside `advanceAndPersist` after canonical completion.
6. **Non-mergeable gate.** Before emitting ingest `stage_completed` with `mergeable: false`, validate the committed record and policy. Denial means no canonical completion.
7. **Control gate.** Pending-review approval validates before ingest `stage_review_approved`; control advancement validates and captures a locator before killing any active session. A denial performs no kill, approval, merge, or canonical completion. Canonical `State.PendingReviews` is the single pending-review authority. `pending-review.json` is regenerated as a derived compatibility projection; it is never loaded as authority once a canonical snapshot exists, except for one-time bootstrap import. `l.cooks.pendingReview` is a memory-only index rebuilt from canonical state, never an independent store. `PendingReviewNode` gains a versioned optional `ApprovalState` with `approved_at`, actor, reason, locator reference, validated record blob digest, resolver snapshot time, and last validation diagnostic. Ingest `stage_review_approved` writes that state and keeps the pending-review node; canonical completion or terminal disposition removes the node. Restart can therefore distinguish never-approved from approved-but-not-yet-completed, and the loop pending-review reconciler is the sole resume owner for approved-but-not-yet-completed review.
8. **Recovery gate.** Startup/cycle reconciliation of canonical `merged` stages uses the same post-merge authorization path. Startup recovery first classifies writer process liveness: a live/adopted writer remains `running`, a never-started dispatch may reset to pending, and a processless post-exit `running` stage is transitioned to canonical `writer_exited` before migration, evidence retry, stale-dispatch reset, merge recovery, or completion decisions. Due evidence retry nodes reconcile before stale-dispatch reset, and stale-dispatch reset never clears `writer_exited`, `merged`, or a stage with a durable retry node. Startup recovery of old `merging` stages re-establishes whether the merge fact landed, emits `merge_completed` only for a proven landed merge, and then enters the same authorization path. For non-factory orders this recovery path auto-allows and emits `stage_completion_authorized`; it never leaves ordinary orders stranded in `merged` after a crash.

For non-factory orders, policy auto-allows after the merge fact and the loop immediately emits `stage_completion_authorized`; their external behavior remains unchanged. The canonical split is general because merge fact and completion are genuinely distinct for all orders, but only factory evidence policy can deny authorization.

Resolver-unverified outcomes use machine-owned retry rather than fake human approval:

- `EvidenceRetryNode` is versioned canonical state on the stage. It carries order/stage/attempt identity, locator reference, resume action (`pre_merge_completion`, `non_mergeable_completion`, or `post_merge_authorization`), ordered last issues, retry count, next retry time, and the backoff parameters.
- Retry state changes are ingest `stage_evidence_retry_scheduled` events, not untracked memory. The initial unverified denial emits this event through the mutation executor and creates the node. Each failed due revalidation emits the same event with incremented retry count, refreshed issues, and recomputed `next_retry_at`. A successful revalidation emits ingest `stage_evidence_retry_resolved`, removing the node before the resumed completion/authorization event. Retry exhaustion or a changed non-retry denial emits ingest `stage_evidence_retry_exhausted`, removes the node, and then emits `stage_review_parked`.
- Retry backoff is exact: initial denial creates the node with retry count zero and first retry after 30 seconds. Each due revalidation increments the count, the delay doubles after each failed revalidation, the cap is 10 minutes, and the 12th consecutive failed revalidation exhausts the budget. The loop's injected clock computes `next_retry_at`; there is no hot-loop revalidation.
- While the retry node exists, dispatch and human approval are blocked for that stage, but no synthetic `stage_review_approved` is emitted. At the due time the main loop revalidates with a fresh snapshot. An allow directly resumes the stored completion/authorization path. A persistent resolver failure schedules the next backoff. After attempt 12, or when the denial changes to malformed evidence or schema-valid negative evidence, the stage parks for control with the last diagnostic.
- Post-merge `unverified` leaves the stage canonical `merged` with retry metadata. Pre-merge/non-mergeable `unverified` leaves the stage canonical `writer_exited` with retry metadata. Neither state can emit merge, completion, authorization, loop completion, or backlog `done`; both are order-blocking for dispatch.

Post-merge non-retry denial outcomes are explicit:

- `validation_failure`: emit the audit event and ingest `stage_review_parked` with the merged locator reference so repair/control can act. The physical merge is never rolled back by the gate.
- `control_required`: emit the audit event and ingest `stage_review_parked` with the schema-valid blocked/rejected outcome reference. Repair/rework/control decisions are explicit.

When parking a merged stage, the reducer may clear merge-in-progress metadata only after the merged locator reference and merge fact are durable in canonical state. A crash after `merge_completed` therefore never loses the knowledge that the merge landed.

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

The control-plane command surface is the existing NDJSON control API. Schema v1 adds no override command. `ControlCommand` gains optional `actor`, `reason`, `stage_id`, `attempt_id`, `before_stage_id`, `stage_class`, and `mode` fields. `stage_index` may remain only as a compatibility input for older clients and is resolved to immutable identity before validation. `actor` and `reason` are required for every factory evidence disposition command; `prompt` remains human/scheduler feedback and cannot substitute for `reason`. Unsupported or contradictory stage classes fail closed.

Exact command/disposition mapping:

| Decision | Command surface | Stage/order disposition |
| --- | --- | --- |
| retry implementation | `requeue` with `order_id`, `stage_id`, `attempt_id` when retrying a specific evidence attempt, `actor`, and `reason`; legal only for a failed/cancelled implementation-classified stage, a machine retry exhausted solely for `unverified` resolution, or a review stage parked for implementation `blocked` when the actor/reason records that the typed blocker has cleared | Selected unfinished stage returns to `pending` with a new attempt sequence; completed history and evidence remain unchanged; order returns to `active`; not terminal |
| implementation repair/rework | `repair-stage` with `order_id`, target `stage_id`, `mode: implementation_repair` or `implementation_rework`, `actor`, `reason`, and optional `prompt` | The failed/parked evidence attempt is terminalized as `failed` if it is still `review`; a pending implementation-classified repair/rework stage with a fresh immutable `stage_id` is inserted immediately after the most recent implementation-classified stage in the current PR lineage and before any following quality/reflect stage; when the trigger is a quality outcome, a pending quality retry with its own fresh ID is also inserted immediately after that repair/rework stage and before `reflect`; order is `active`; not terminal |
| direct quality retry | `repair-stage` with target `stage_id`, `mode: quality_retry`, `actor`, and `reason`; legal only when the quality writer's typed blocker is `temporary_external_unavailable` or `verification_unavailable` with a basis | The prior quality attempt is terminalized as `failed` if still `review`; a pending `quality_retry` stage with a fresh immutable ID is inserted immediately after the most recent quality-classified stage and before the first following `reflect` stage; order is `active`; not terminal |
| park | existing `park-review` with `order_id`, `actor`, and `reason` | Current stage is `review`; downstream unfinished stages remain pending; order remains `active` but cannot dispatch past review; not terminal |
| escalate | `park-review` with actor/reason, optionally followed by `add-stage` for a `scheduler_decision` stage using `before_stage_id` | Same parked state as park; escalation records why a decision is required; not terminal |
| abort active order | new `abort-order` with `order_id`, `actor`, and `reason` | Valid only before the stage is `merging`/`merged` or carries a merged locator fact. The current unfinished stage becomes `failed`, downstream unfinished stages remain pending, completed stages remain unchanged, and the order becomes `failed`. Explicit `requeue` or `repair-stage` is required for future work. No loop `order.completed` or backlog `done` |
| close incomplete/abandon | new `close-incomplete` with `order_id`, non-empty `actor`, and non-empty `reason` | Unfinished stages become `cancelled`, completed stages remain unchanged, pending review is removed, the canonical order becomes `cancelled`, and the legacy active-queue projection is removed only after the canonical close event is durable. No loop `order.completed` or backlog `done` |

Abort means the current attempt/order failed but may be explicitly requeued or repaired later. Close-incomplete means abandonment of this factory order as an audited non-completion decision; the scheduler must not silently requeue it as if successful or as ordinary retryable failed work. Neither mutates evidence verdicts. Existing `reject` and `request-changes` remain pending-review dispositions: `reject` is order-terminal failure unless explicitly requeued/repaired, while `request-changes` is stage-terminal failure pending scheduler repair. Both gain actor/reason audit and both use the preservation rules below.

Common denial-before-side-effect rule: every disposition first validates command shape, actor/reason, immutable stage/attempt identity, stage classification, current canonical state, expected topology version, and legal evidence transition. A denial writes only the control error acknowledgement and diagnostic audit event; it does not kill a session, create/delete a ref, emit a canonical stage/order event, clean a worktree, enqueue/invoke a merge, or change dispatch state.

Repair/retry sequence:

1. Validate the command and legal transition, including the quality writer's typed blocker class for direct quality retry.
2. Capture the current locator reference and preserve any committed negative evidence before mutation.
3. Inside the mutation executor, plan and apply one ingest `stage_repair_planned` event with a deterministic repair plan ID, order, target stage/attempt, mode, actor, reason, expected topology version, pre-minted stage IDs, class metadata, and exact mutations. The reducer atomically terminalizes a `review` target as `failed` when required while carrying forward any landed merge fact/locator reference, leaves already `failed`/`cancelled` history unchanged, resets a retry target to `pending` with a new attempt sequence, or inserts the correctly positioned repair/rework/quality-retry stage. Insertion identity is immutable; array position is derived only for display/projection.
4. Regenerate the legacy projection from canonical topology. Emit the control acknowledgement only after the canonical mutation is durable; projection rewrite failure is retried by the next cycle and never changes canonical truth.
5. A crash before the mutation snapshot means no pipeline mutation happened and the command can retry idempotently. A crash after it means terminalization/reset/insertion is one durable canonical transition. Completed evidence history is never rewritten.

Abort-order sequence:

1. Validate actor, reason, order, immutable identity, and state. Deny when the current stage is `merging`/`merged` or its locator carries a landed merge fact; use repair, park, or close-incomplete there because a landed/unknown merge must not be hidden.
2. Capture the current locator and create/verify a preservation ref when committed negative evidence exists.
3. Kill an active session only after capture/preservation. Do not delete the worktree or branch yet.
4. Emit ingest `stage_failed` with actor, reason, immutable identity, and locator reference through the mutation executor. The reducer marks the current unfinished stage failed and the order failed while leaving downstream pending stages and completed stages unchanged.
5. Only after that canonical event may preservation-safe cleanup remove the worktree. No completion events or backlog `done` are emitted.

Close-incomplete event sequence and safety rules:

1. Validate command shape, actor, and reason.
2. Capture the current record locator reference when one exists. If the current stage is `merging`, deny the command as temporarily unsafe until merge reconciliation reaches `merged` or `failed`; cancellation must not lose an unknown in-flight merge fact. If it is canonical `merged` or a parked/review stage whose locator carries a landed merge fact, closing is allowed but never rolls back the merge.
3. If the locator contains committed negative evidence, create and verify the preservation ref before killing or cleanup. The ref name is `refs/noodle/factory-evidence/<order-id>/<stage-id>/<attempt-id>/<preserved-commit>` and points at that same preserved commit: the branch-head commit that contains the record commit before merge, or the merged record/integration commit that proves the record when already in mainline. Including the commit in the name prevents one retry from overwriting another attempt's negative evidence.
4. Kill an active session only after locator capture. Remove no worktree and delete no branch before canonical closure is durable.
5. Emit ingest `order_closed_incomplete` with order, stage/attempt identity, actor, reason, locator reference, and preservation ref. The reducer cancels all unfinished stages, leaves completed stages untouched, removes pending review, marks the canonical order `cancelled`, and records the close metadata.
6. Only after that canonical event may cleanup remove a worktree directory and the legacy active-queue projection remove the order. Cleanup must not delete the preservation ref. Branch deletion is allowed only after verifying the preservation ref or mainline containment retains the record commit; close-incomplete itself never force-deletes the only negative-evidence ref.
7. No ingest `stage_completed`, ingest `stage_completion_authorized`, loop `stage.completed`, loop `order.completed`, or backlog `done` is emitted for the closed stage/order.

Existing `controlReject` and `controlRequestChanges` must use the same preservation rule before force-cleaning pending work. Their canonical rejection/change events must be durable before cleanup. If preservation ref creation or verification fails, the control command fails and destructive cleanup does not run. Worktree prune/GC paths must treat `refs/noodle/factory-evidence/` as negative-evidence retention and must not use patch equivalence or branch deletion to erase the only copy of blocked/rejected evidence.

Factory control advancement has one additional durability rule: because the existing manual advancement path bypasses merge, it must create and verify a preservation ref for the validated record lineage before killing the active session. The locator then refers to that retained commit even if the worktree is later cleaned. A factory control advance that cannot preserve the committed evidence is denied before the kill.

## Record locator persistence and read semantics

The gate reads committed content, never an event payload, transcript, uncommitted file, or mutable primary checkout. Factory record lineage is distinct from target-repository implementation PR lineage resolved externally.

Locator state is minimized and copy-safe:

- `RecordLocator` is stored once in canonical stage history as an append-only versioned value. A stage may have pre-merge and merged locator versions. Older versions remain audit history.
- `LocatorRef` is the only value copied into merge recovery, pending review, evidence retry, approval, migration, rejection/request-changes, control advancement, and close-incomplete payloads. It contains schema version, order ID, stage ID, attempt ID, and locator version. It contains no Git coordinates.
- Full locator payloads appear only in canonical events that capture a new locator version, such as pre-merge completion capture, merged-fact capture, or explicit control capture. The reducer validates identity and stores the immutable version on the stage. Later events carry `LocatorRef` and fail structural validation if the referenced version does not exist or its stage/attempt identity does not match.
- Writer-only branch head and record-commit diagnostics stay in CLI output. They are not copied into runtime/control state.
- `worktree_path` is derived from runtime configuration when needed and is not persisted. Mutable display indexes are not locator identity.

`RecordLocator` schema version 1 fields:

| Field | Meaning and requiredness |
| --- | --- |
| `schema_version`, `order_id`, `stage_id`, `attempt_id`, `locator_version`, `factory_stage_class`, `record_path` | Always required |
| `capture_state` | `pre_merge`, `merged`, `pending_review`, or `control`; always required |
| `captured_at`, `locator_source` | Always required; source is writer-independent runtime capture |
| `worktree_name` | Present when a local worktree lineage exists; retained after cleanup |
| `source_kind`, `source_ref`, `source_head` | Required for pre-merge capture. Kind is `worktree_branch` or `remote_sync_branch`; ref/head pin the exact committed source lineage |
| `integration_ref`, `pre_merge_integration_head` | Required for mergeable stages. These support crash reconciliation after a physical merge and before a merge fact |
| `record_commit`, `record_blob_sha256` | Required for pre-merge runtime capture from committed content |
| `merge_commit`, `merged_record_commit`, `merged_blob_sha256` | Required after a landed merge; absent before merge and never sentinel-filled |
| `preservation_ref`, `preserved_commit` | Required when negative or control-advanced evidence needs retention; absent otherwise |

`record_blob_sha256` and `merged_blob_sha256` are lowercase hex SHA-256 digests of the exact record bytes, independent of the repository object hash. `merge_commit` means the factory integration-ref head immediately after the serialized merge operation, even when the operation fast-forwarded rather than creating a merge object. Validation never treats dirty primary checkout files as evidence; it reads Git objects at named commits.

Capture timing:

1. Writer validation reports writer branch head and latest record-touching commit as diagnostics after the writer commits. They are not persisted authority.
2. When the loop observes writer exit, it first emits ingest `stage_writer_exited`. For a factory evidence-bearing stage, it then independently reads current branch/sync head, integration ref/head, computes the latest record-touching commit and blob digest, and emits ingest `stage_record_locator_captured` with full pre-merge locator version 1. Policy evaluation starts only after both canonical mutations are durable.
3. If a blocking `stage_message` or control action needs a locator before normal writer-exit handling, the same capture event runs first against the currently committed head. That early capture is immutable audit history; the post-exit gate captures a new version if the head moved.
4. A validated pre-merge `stage_completed` carries only `LocatorRef` for the already-durable pre-merge version. Denials, parking, approval, evidence retry, control advancement, close-incomplete, rejection, and request-changes likewise carry only `LocatorRef`; if the failure is that no committed record exists, they carry no reference rather than inventing one.
5. The merge boundary rechecks source head before invoking merge. The merge worker returns structured merge outcome data before cleanup can delete source refs. The main loop computes or validates merged record commit/blob at the exact post-merge integration head and includes the full merged locator version in ingest `merge_completed`; that event is itself the merged-locator capture as well as the merge fact.
6. Recovery never trusts ephemeral session state when a persisted locator exists.

Read semantics:

- Before merge, validation reads the record at the exact captured source head. Because the writer has exited and the stage owns that lineage until merge/disposition, any branch-head change after capture is stale/external interference and fails closed. A retried or repaired attempt captures a new locator rather than reusing the old head.
- The merge boundary rechecks that the source branch/sync head still equals the captured pre-merge head before invoking merge. A mismatch emits no merge invocation and is typed `ambiguous`/`stale_locator`; it is never treated as a legal silent update.
- Immediately after merge, validation reads the record at the exact captured `merge_commit` and proves `merged_record_commit` is an ancestor of that commit and the blob digest matches the merged blob captured there. The normal merge operation may legally rebase the source branch, so `merged_record_commit` can differ from the pre-merge record commit even for the same blob; the post-merge commit/containment proof is authoritative. Later mainline movement is irrelevant to that stage's authorization.
- Physical-merge recovery compares the persisted pre-merge integration head, source head, record commit/blob, and current integration ancestry. If exactly one landed lineage after the pre-merge integration head proves the record, recovery can emit `merge_completed`. If no lineage proves it, recovery emits `merge_failed` or requeues merge according to state. If multiple or inconsistent candidates exist, recovery is ambiguous and fails closed.
- Repair, rework, and quality-update stages do not mutate or reinterpret an older stage locator. Each new stage/attempt captures its own locator. Policy uses classified stage history to choose the latest legal evidence-bearing stage; containment of older merge commits in mainline is lineage proof, not permission to read a newer ambiguous blob for an old stage.
- The target PR head freshness rule is separate from factory record location. It always comes from the fresh external resolver snapshot for the current transition attempt.
- If the original pre-merge branch is missing and the merge never landed, there is no authoritative record; reconstruction/requeue or non-completion control is required. If the merge landed, absence of the original branch is not fatal because the merged commits are authoritative.
- Multiple candidate locators, disagreement about the record blob, inability to prove containment, or a missing preservation ref for negative evidence are typed `ambiguous`/`record_unavailable` failures. Resolution never guesses.

Resolution precedence applies only to legacy/recovery discovery when no exact persisted locator exists. Once a versioned locator exists, its pinned commits and preservation refs win over rediscovery. For discovery, use confirmed merged factory mainline lineage first, live active worktree locator second, pending-review locator reference third, remote sync branch fourth, exactly one unambiguous retained unmerged branch fifth, otherwise missing or ambiguous. An older merged record never outranks an unmerged current-stage update for the current milestone.

## Migration runtime ownership

Migration support lands after the mutation/identity/topology/classification foundations and before enforcement. The executable owner is a loop-owned migration reconciler in `noodle/loop/factory_delivery_migration.go`; it is not just a helper package. The pure planner remains in `noodle/factorydelivery/migration.go`.

The central serialization choice is that **migration never writes delivery-record content directly**. Therefore no migration worktree, merge path, or per-order record-write lock is needed. Only classified evidence-owning stages write evidence. The migration reconciler classifies stages, preserves in-flight evidence refs, validates durable inputs, resets/inserts pipeline stages, and stores a validated `BackfillInput` in the inserted repair stage metadata for that stage to apply. This keeps writer/evidence ownership and normal merge/evidence enforcement intact.

Durable migration state is a versioned canonical `FactoryDeliveryMigrationNode` on the order node with states `pending`, `applying`, `completed`, or `failed`, deterministic plan ID, actor/reason, timestamps, locator references/preservation metadata, expected topology version, and typed failure issues. Its only writer is the mutation executor, invoked by the loop migration reconciler. Concurrent control, dispatch, completion, and migration mutations are serialized by the same executor.

Every durable migration transition is ingest `factory_delivery_migration_updated`, carrying deterministic migration plan ID, order, state, actor/reason, typed issues, expected topology version, stage IDs/classes, and exact stage classification/reset/insertion mutations. The reducer applies each event as one canonical transition and the projection is regenerated from canonical state. A crash in `applying` is interpreted from the versioned snapshot: if the completed transition is absent, no topology mutation landed; if it is present, migration is complete. Preservation refs use deterministic names, so re-running preparation after a crash is idempotent.

Runtime transition order:

1. During startup reconciliation, after canonical state/pending review/adopted sessions are loaded, the loop first reconciles writer process liveness and emits `stage_writer_exited` for processless post-exit running stages. Due evidence retry nodes reconcile next, stale-dispatch reset then handles only never-started or failed-launch dispatching/running stages, and only after those facts does the loop scan active factory orders for missing schema-v1 evidence, missing immutable identity, or missing/invalid stage classification. This scan still precedes merging-stage recovery authorization and the first dispatch cycle.
2. Admission is continuous, not startup-only. The same migration/classification check runs after every orders-next promotion, control enqueue/edit/add-stage, repair topology mutation, and before completion/redispatch of any migration-pending order. A post-startup unclassified factory-shaped order cannot bypass the scan.
3. An order needing migration is marked by a canonical migration node in state `pending`. Dispatch planning adds every order whose migration node state is `pending`, `applying`, or `failed` to `blockedOrders` with reason `factory_delivery_migration`, so no legacy stage is redispatched before migration.
4. If a writer is active/adopted or the current stage is dispatching/running/merging, migration remains `pending` and performs no pipeline mutation. The writer may finish its current process, but the completion gate treats every non-`completed` migration state as non-advanceable. When the writer result is observed, the loop first emits `stage_writer_exited`; it does not evaluate evidence or enter merge while migration is pending. The loop then captures any committed record locator before migration can terminalize, reset, or clean that attempt. The migration reconciler runs in that canonical post-writer-exit state. This ordering breaks the circular wait: migration never races a live writer, and a dead writer cannot hold the order in `running` forever.
5. When the current stage is canonically processless (`writer_exited`, `review`, or `merged`), the reconciler transitions `pending -> applying` through the mutation executor. A canonical `merged` stage permits only non-destructive migration operations that preserve the merge fact and locator; it never resets or hides that stage. Outside canonical mutation the reconciler may perform read-only validation and idempotent preservation-ref creation. It then computes the idempotent plan.
6. When the plan is ready, the reconciler emits one `factory_delivery_migration_updated` transition to `completed` whose payload atomically classifies stages, upgrades never-started writer instructions, cancels/resets an exited in-flight attempt, inserts identity-bearing implementation repair/rework or quality retry stages, or makes no change when only classification was missing. Inserted repair stages carry the validated structured `BackfillInput`; they perform any actual record commit through the normal writer/commit/merge/evidence path.
7. The reducer applies that `completed` transition atomically and the projection is regenerated; only then does dispatch unblock. `completed` means required classification/pipeline migration is durable, not that evidence is already valid. Failure emits the same event type with state `failed`, typed issues, and a control-visible reason; failed migration blocks dispatch rather than falling back to legacy behavior.
8. If the process crashes before `applying`, nothing happened. If it crashes in `applying` before the completed snapshot, startup returns the order to `pending` and reruns the idempotent planner. Existing preservation refs and deterministic stage IDs make duplicate insertion impossible. No delivery-record write can be half-owned by migration because migration never writes record content.

Durable migration inputs must name the order, source record path and commit, source PR/revision metadata, each migrated field, durable evidence references, actor/control path, reason, and timestamp. Durable sources are committed records, target-repository branches/PRs/CI objects, committed fixtures, and backlog issue metadata. Transcripts, ephemeral events, `stage_message`, shell output caches, and unsupported claims are denied. The validated input is copied into the repair stage's durable stage metadata; the repair writer must copy the provenance into the record when it commits the backfill.

Legacy-order rules:

- A legacy stage that has never started remains in place. Migration only classifies it, assigns immutable identity if bootstrap has not already done so, upgrades its writer instructions, and marks migration complete after any required earlier-stage evidence action.
- An in-flight legacy writer is never concurrent with migration. While it is running/adopted, migration remains pending and completion is non-advanceable. After the writer exits and `stage_writer_exited` is durable, migration captures and preserves any committed locator/negative evidence before terminalizing that unfinished attempt as cancelled with reason `schema_migration`, resets the stage to pending with schema-v1 writer instructions and a new attempt sequence, and redispatches it. Migration does not trust partial in-flight output merely because the process exited; honest work can be rerun from durable issue/target-repository inputs. The cancelled attempt and preservation ref remain audit history.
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

The plan adds one loop audit event type, `factory.delivery_gate_denied`, carrying order, stage/attempt identity, locator reference, denial class, and ordered validation/resolution issue codes. Denial classes are `validation_failure` for malformed/stale/missing evidence, `unverified` for resolver or locator unavailability, and `control_required` for schema-valid implementation `blocked`, quality `reject`, or quality `blocked`. The event is diagnostic; canonical state changes still occur through ingest events.

Required ordered sequences:

| Case | Required ordering |
| --- | --- |
| blocking `stage_message` | ingest `stage_writer_exited` -> ingest `stage_record_locator_captured` when committed record bytes exist -> read blocking `stage_message` -> scheduler notification best effort -> ingest `stage_review_parked` with the durable locator reference when one exists and the reason; no ingest `stage_completed`, no merge, no ingest `merge_completed`, no authorization, no loop completion |
| pre-merge validation failure | ingest `stage_writer_exited` -> ingest `stage_record_locator_captured` when committed record bytes exist -> loop `factory.delivery_gate_denied` with `validation_failure` -> ingest `stage_review_parked` with the locator reference when one exists/repair reason; no ingest `stage_completed`, no merge enqueue/invocation, no ingest `merge_completed`, no authorization, no loop completion |
| pre-merge schema-valid negative outcome | ingest `stage_writer_exited` -> ingest `stage_record_locator_captured` -> loop `factory.delivery_gate_denied` with `control_required` -> ingest `stage_review_parked` with the negative-outcome locator reference; no merge or completion |
| merge failure after validation passed | ingest `stage_writer_exited` -> ingest `stage_record_locator_captured` -> validation allow -> ingest `stage_completed` (`mergeable: true`) -> physical merge failure -> structured worker failure -> ingest `merge_failed` through the mutation executor -> ingest `stage_review_parked` for conflict review or ingest `stage_failed` for terminal failure; no ingest `merge_completed`, no authorization, no loop completion |
| stale/ambiguous source head at merge boundary | ingest `stage_completed` (`mergeable: true`) -> merge-boundary recheck mismatch -> loop `factory.delivery_gate_denied` -> ingest `stage_review_parked` with the durable pre-merge locator reference; no merge invocation, no ingest `merge_completed`, no authorization, no loop completion |
| queued/direct merge success fact | ingest `stage_completed` (`mergeable: true`) -> physical merge success -> structured worker fact -> main-loop mutation executor emits ingest `merge_completed` with integration heads and the full merged locator version; canonical stage is `merged`, not completed |
| post-merge resolver unavailability | ingest `merge_completed` -> loop `factory.delivery_gate_denied` with `unverified` -> ingest `stage_evidence_retry_scheduled`; canonical stage remains `merged` and blocks downstream dispatch, no human approval requirement, no authorization, no loop completion; later retry starts a fresh validation attempt |
| pre-merge/non-mergeable resolver unavailability | ingest `stage_writer_exited` -> ingest `stage_record_locator_captured` when committed record bytes exist -> loop `factory.delivery_gate_denied` with `unverified` -> ingest `stage_evidence_retry_scheduled`; canonical stage remains `writer_exited` and blocks downstream dispatch; no ingest `stage_completed`, no merge, no authorization, no loop completion while unverified |
| post-merge validation/control denial | ingest `merge_completed` -> loop `factory.delivery_gate_denied` -> ingest `stage_review_parked` with merged locator reference; no authorization or loop completion |
| post-merge allow | ingest `merge_completed` -> ingest `stage_completion_authorized` -> canonical stage completion/advancement -> loop `stage.completed`; if final, loop `order.completed` then backlog `done` |
| evidence retry exhaustion | loop `factory.delivery_gate_denied` with final diagnostic -> ingest `stage_evidence_retry_exhausted` -> ingest `stage_review_parked` for control with last diagnostic; no completion |
| non-mergeable validation/control denial | ingest `stage_writer_exited` -> ingest `stage_record_locator_captured` when committed record bytes exist -> loop `factory.delivery_gate_denied` -> ingest `stage_review_parked` with locator reference when one exists and validation/control reason; no ingest `stage_completed`, no loop completion |
| non-mergeable final advancement | ingest `stage_writer_exited` -> ingest `stage_record_locator_captured` when the stage is evidence-bearing -> validation allow -> ingest `stage_completed` (`mergeable: false`) -> loop `stage.completed` -> loop `order.completed` when final |
| denied pending-review approval | control validation denial -> control ack error plus loop `factory.delivery_gate_denied`; no ingest `stage_review_approved`, no ingest `stage_completed`, no merge enqueue/invocation, no authorization, no loop completion; canonical pending review remains |
| allowed pending-review approval | fresh validation allow against a durable locator -> ingest `stage_review_approved` with durable approval metadata -> ingest `stage_completed` -> merge/non-merge sequence above |
| rejection | ensure locator capture exists -> preserve negative evidence -> ingest `stage_review_rejected` with actor/reason -> preservation-safe cleanup; no approval, completion, merge, or backlog `done` |
| request changes | ensure locator capture exists -> preserve negative evidence -> ingest `stage_review_changes_requested` with actor/reason -> preservation-safe cleanup; no completion or backlog `done` |
| denied control advancement | validation denial -> control ack error plus audit event; no session kill, no locator destruction, no ingest `stage_completed`, no canonical advancement |
| allowed control advancement | ingest `stage_record_locator_captured` or reuse the exact current durable capture -> validate -> create/verify evidence preservation ref -> kill active session -> ingest `stage_writer_exited` if the process had not already exited -> ingest `stage_completed` using the captured locator reference -> canonical completion -> loop projection |
| denied repair/retry/abort disposition | control validation denial -> control ack error plus audit event; no kill, no evidence-terminalizing event, no pipeline mutation, no cleanup, no completion |
| allowed repair/retry disposition | validate actor/reason/mode -> ensure locator capture exists/preserve negative evidence -> mutation executor applies ingest `stage_repair_planned` atomically terminalizing/resetting/inserting the planned identity-bearing stage mutation -> projection regeneration -> control ack; no evidence verdict is mutated |
| abort-order | validate actor/reason/state -> ensure locator capture exists/preserve negative evidence -> kill only when safe -> ingest `stage_failed` with actor/reason/locator reference when one exists -> preservation-safe cleanup; current stage failed, downstream pending unchanged, order failed, no loop completion/backlog `done` |
| close-incomplete | validate actor/reason -> ensure locator capture exists/preservation ref -> kill only when safe -> ingest `order_closed_incomplete` -> preservation-safe cleanup; no completion events or backlog `done` |

Tests assert ordered sequences and terminal canonical state, not just presence or absence. Because canonical ingest events and loop lifecycle events use separate streams, ordered-event tests must use an in-process ordered emission harness rather than comparing unrelated sequence numbers.

Crash durability matrix:

| Crash point | Durable fact after restart | Required recovery |
| --- | --- | --- |
| before mutation snapshot write | no canonical mutation or applied-mutation registry entry | retry the operation idempotently |
| after mutation snapshot write, before projection write | canonical mutation and its applied-mutation registry entry are durable; projection may be stale | regenerate complete projection before dispatch; exact retry returns `duplicate_applied` |
| before ingest `stage_writer_exited` | stage is still running/pending even if the process has exited; no capture, merge, or completion fact | reconcile process liveness: adopt a live writer, reset only a never-started dispatch, or emit `stage_writer_exited` for a processless post-exit attempt |
| after ingest `stage_writer_exited`, before locator capture | canonical `writer_exited`; no capture or completion fact | capture committed record lineage if present, then run migration/policy; never reset the stage merely because no process exists |
| after ingest `stage_record_locator_captured`, before gate decision | canonical `writer_exited` plus immutable locator version | evaluate or re-evaluate the gate using that durable reference; denial events may reference it |
| before ingest `stage_completed` | stage is canonical `writer_exited`/pending; no merge or completion fact | run migration first when pending, otherwise validate from the captured locator before any new completion attempt |
| after ingest `stage_completed`, before merge side effect | canonical `merging` plus pre-merge locator version | validate locator again, then requeue or fail merge; no completion |
| during/after physical merge but before structured worker fact reaches main loop | canonical `merging`; Git may or may not contain the merge | reconcile using pre-merge integration head/source head/record blob; emit `merge_failed` for no landed merge, capture/prove the landed integration head and emit `merge_completed`, or fail closed as ambiguous; never authorize without post-merge validation |
| after ingest `merge_completed`, before validation | canonical `merged` with integration heads/locator reference | rerun post-merge gate; no need to guess whether merge landed |
| after audit denial but before retry/park canonical event | canonical `merged` or `writer_exited` remains; audit event may be missing because it is diagnostic | revalidate and re-emit denial, retry, or allow; absence of audit is not failure |
| after ingest `stage_evidence_retry_scheduled` | retry count, next retry time, resume action, and locator reference are durable | due-time reconciliation revalidates fresh; no hot loop and no synthetic approval |
| after ingest `stage_review_parked` | stage `review` with locator reference | approval/rejection/request-changes/repair paths revalidate and preserve evidence |
| after ingest `stage_review_approved`, before ingest `stage_completed` | stage `review` plus canonical approved pending-review approval state and locator reference | the canonical pending-review reconciler is the sole resume owner; it revalidates fresh evidence and either emits the completion event or denies; approval alone never completes or strands the stage |
| after ingest `stage_failed` for abort | current stage failed and order failed; locator/preservation metadata durable | cleanup may proceed only under preservation rules; explicit requeue/repair is required for future work |
| after ingest `stage_repair_planned` | retry/reset/insertion and any review terminalization are durable as one canonical transition | projection may be replayed; deterministic stage IDs prevent duplicates and evidence history is not rewritten |
| after ingest `factory_delivery_migration_updated` | migration state and topology mutation are durable according to the snapshot | pending/applying recovery reruns idempotently; completed migration is not duplicated |
| after ingest `stage_completion_authorized` | canonical stage/order completion is durable | gate recovery must not re-deny or mutate history; loop projection side effects follow existing completion recovery semantics |
| after ingest `order_closed_incomplete` | order cancelled with unfinished stages cancelled and locator/preservation metadata durable | cleanup may proceed only under preservation rules; never emit completion/backlog done |

Events emitted before a crash or before an earlier transition attempt are historical context. Ordered-event assertions start at the current validation/merge attempt and must still prove no new successful loop completion after a denial.

## Design choices

Three mutation/durability architectures were considered:

1. **Chosen: one mutex-serialized mutation executor plus versioned atomic snapshots and a durable applied-mutation registry.** This matches the existing snapshot/effect-ledger design, avoids a general event-sourcing rewrite, and gives exact crash boundaries. The registry proves whether an exact retry already landed; topology nodes and deterministic stage IDs make retried topology construction converge.
2. **Durable canonical event journal.** Stronger audit fidelity, but it is a broader infrastructure rewrite than this evidence gate needs. It remains a possible future architecture, not a prerequisite here.
3. **Mutex only, without changing crash claims.** Rejected. A lock does not prove what happened across a process crash.

Three topology synchronization architectures were considered:

1. **Chosen: canonical topology authoritative, complete legacy projection regenerated.** This removes positional reverse synchronization as a live mutation path and represents insertion/reordering naturally.
2. **Exact bidirectional insert/delete/reindex synchronization.** Rejected. It preserves two sources of truth and makes every canonical-only field a divergence risk.
3. **Keep positional legacy sync and forbid insertion.** Rejected because migration/repair needs audit-preserving insertion and positional identity is exactly the defect under review.

Three projection compatibility architectures were considered:

1. **Chosen: strict legacy-compatible `orders.json` plus canonical consumers reading canonical state.** Existing `orderx` validation and scheduler wire consumers remain safe, while canonical-only status/detail lives in the canonical snapshot and additive `extra` metadata. Runtime mutation planning no longer treats `orders.json` as authority.
2. **Migrate `orders.json` and every consumer to canonical statuses.** More honest externally, but a wider coordinated schema migration across scheduler validation/repair and external consumers than this evidence gate needs.
3. **Write canonical statuses before consumer migration.** Rejected because the live validation path treats them as corrupt scheduler state and can enter repair rewrite loops.

Three post-writer-exit lifecycle/capture architectures were considered:

1. **Chosen: explicit `writer_exited` lifecycle fact plus capture-before-decision mutations.** Migration, evidence retry, stale-dispatch recovery, completion, and control all share one canonical processless/pre-completion state, and minimized locator references are emitted only after the referenced version is durable.
2. **Infer writer exit from process handles.** Rejected because process tables are ephemeral and crash recovery cannot distinguish a dead writer from a never-started dispatch safely.
3. **Atomic capture-plus-denial events only.** This can work for denial paths but duplicates capture logic across every transition and still does not define the lifecycle state needed by migration and stale-dispatch recovery.

Three completion architectures were considered:

1. **Chosen: split merge fact from completion authorization.** `merge_completed` records a durable merge fact and `stage_completion_authorized` records the policy-allowed completion. This fixes the root reducer contradiction while preserving crash recovery and allowing post-merge resolver freshness checks.
2. **Binding pre-merge validation only.** This is smaller, but cannot respond to target PR movement or resolver unavailability after the merge and cannot prove the exact validated blob landed. It also leaves ambiguous what a crash after physical merge means.
3. **Post-merge validation inside `advanceAndPersist` without reducer changes.** Rejected: canonical `merge_completed` already completes the stage/order, so suppressing later loop events would corrupt restart state and hide completion rather than prevent it.

The record contract remains versioned YAML frontmatter in the current Markdown record because it keeps one durable file, uses the YAML library already in Noodle, preserves the readable narrative, and gives the runtime a strict boundary. A JSON sidecar can disagree with Markdown, and heading/prompt-only validation cannot enforce typed state.

## Constraints and principles

- Keep validation at boundaries and keep schema/policy logic pure. Apply [[principles/boundary-discipline]] and [[principles/encode-lessons-in-structure]].
- Treat identity, topology ownership, merge facts, evidence authorization, and projections as separate durable facts rather than patching late validation onto completion. Apply [[principles/foundational-thinking]] and [[principles/redesign-from-first-principles]].
- Serialize migration, writer, merge, and control mutations structurally. Apply [[principles/serialize-shared-state-mutations]] and [[principles/make-operations-idempotent]].
- Migrate active callers before enforcement rather than preserving legacy fallbacks. Apply [[principles/migrate-callers-then-delete-legacy-apis]].
- Preserve legitimate retry/recovery paths without blocking forever on a human, while keeping resolver retry bounded. Apply [[principles/outcome-oriented-execution]] and [[principles/never-block-on-the-human]].
- Prefer the small canonical record and minimized locator over parallel artifact or copied-state systems. Apply [[principles/subtract-before-you-add]] and compare alternatives per [[principles/exhaust-the-design-space]].
- Prove denial, topology, identity, and crash behavior with ordered real-state tests, not compile-only claims. Apply [[principles/prove-it-works]] and [[principles/fix-root-causes]].
- Noodle already depends on `gopkg.in/yaml.v3`. Preserve Windows path behavior and avoid assuming a Unix-only shell.

## Applicable skills

Implementers should use `go-best-practices` and `testing` for the Go gate and test work, `skill-creator` for changes to the `factory-issue` and `quality` skills, and `quality` to review the completed implementation. Use `plan` only if the accepted scope changes enough to require replanning.

## Phases

1. [[plans/01-factory-delivery-evidence/phase-00-mutation-executor]]
2. [[plans/01-factory-delivery-evidence/phase-01-merge-fact-handoff]]
3. [[plans/01-factory-delivery-evidence/phase-02-immutable-identity]]
4. [[plans/01-factory-delivery-evidence/phase-03-topology-authority]]
5. [[plans/01-factory-delivery-evidence/phase-04-admission-classification]]
6. [[plans/01-factory-delivery-evidence/phase-05-canonical-completion]]
7. [[plans/01-factory-delivery-evidence/phase-06-record-contract]]
8. [[plans/01-factory-delivery-evidence/phase-07-record-locator]]
9. [[plans/01-factory-delivery-evidence/phase-08-resolution-policy]]
10. [[plans/01-factory-delivery-evidence/phase-09-validation-command]]
11. [[plans/01-factory-delivery-evidence/phase-10-stage-writers]]
12. [[plans/01-factory-delivery-evidence/phase-11-migration-backfill]]
13. [[plans/01-factory-delivery-evidence/phase-12-normal-completion-gate]]
14. [[plans/01-factory-delivery-evidence/phase-13-control-path-gate]]
15. [[plans/01-factory-delivery-evidence/phase-14-recovery-gate]]
16. [[plans/01-factory-delivery-evidence/phase-15-rollout-end-to-end]]

Phases 0-4 are structural prerequisites and must land before any repair/migration insertion or enforcement phase. Phase 5 establishes the writer-exited lifecycle and canonical merge/authorization split. Phases 6-10 build the contract, locator, policy, writer validation, and schema-v1 writer instructions on that foundation. Phase 11 implements active-order migration only after identity/topology/mutation ownership and schema-v1 writer instructions exist; migration supplies those instructions to reset or inserted attempts. Phases 12-14 build normal, control, and recovery enforcement behind one disabled rollout flag. Production enforcement remains off until all three paths have parity. Phase 15 enables the flag only after migration is complete and then runs end-to-end proof.

The rollout flag gates only evidence-policy enforcement outcomes: whether validation can deny, retry, park, or block advancement. It does not gate structural lifecycle facts or recovery mechanics. `stage_writer_exited`, locator capture, merge facts, topology mutations, migration reconciliation, executor idempotency, projection regeneration, and writer-liveness reconciliation are active as soon as their owning structural phase lands. With the flag off, validation may record diagnostics but the legacy advancement behavior remains authoritative; with the flag on, normal/control/recovery enforcement switches on together.

## Acceptance criteria

- One serialized mutation executor owns every live canonical mutation and projection regeneration. Static inspection/tests prove reducer application, snapshot persistence, and `l.canonical` assignment are not invoked outside that owner or the narrow bootstrap/disaster-recovery import boundary, unchecked canonical emission cannot suppress failure, and merge workers cannot emit canonical events.
- The durable snapshot contains an applied-mutation registry entry for every mutation class. Crash/retry tests prove exact duplicate mutation IDs return `duplicate_applied` without re-reducing, payload mismatches fail closed, mutations with no effects are still durable, and no caller relies on memory-only ingest state.
- Crash tests prove the snapshot-first mutation contract: no mutation before snapshot write, durable mutation after snapshot write, projection regeneration after projection loss, and no reliance on a nonexistent internal event stream.
- Merge worker tests prove structured integration/ref/head/record facts cross the queue/result boundary before the main loop emits `merge_completed`, including direct and queued merge paths, worker failure, ambiguity, and crash before result drain.
- Canonical/legacy topology tests prove insertion, reset, retry, reorder, scheduler amendment, and terminal-order replacement are represented exactly in canonical state and the regenerated projection. Scheduler amendments cannot mutate or drop busy/terminal stages, replacement preserves retired topology history, unrelated legacy/projection writes cannot erase canonical-only state, and dispatch resolves canonical stages by immutable ID rather than positional legacy rows.
- Projection compatibility tests prove `orders.json` always validates under the existing legacy enum, canonical `writer_exited`/`merged`/retry states use the documented mapping with additive `extra` correlation metadata, scheduler classification metadata stays inside `extra`, and runtime admission/dispatch/migration planners read canonical state rather than the projection.
- Identity tests prove stage IDs and attempt IDs remain stable across insertion/repair/migration, numeric index is display/compatibility only, control index compatibility resolves inside the boundary, and preservation refs contain no mutable positions.
- Writer-exit lifecycle tests prove processless post-exit running stages become canonical `writer_exited` exactly once; live/adopted writers remain running; never-started dispatches are the only stale-dispatch reset cases; migration, evidence retry, completion, and control all use `writer_exited` rather than inventing separate processless states.
- Capture-ordering tests prove no minimized `LocatorRef` is emitted before its referenced locator version is durable. Malformed evidence, blocking `stage_message`, resolver retry, park, approval, control, rejection, request-changes, and close-incomplete paths either reference an existing capture or carry no reference when no committed record exists.
- Dispatch tests prove canonical `merged`, `writer_exited`, `review`, and stages with evidence-retry nodes are order-blocking in `PlanDispatches`/`IsBusy`; no downstream pending stage dispatches before `stage_completion_authorized` or a legal terminal/park disposition.
- Admission tests cover scheduler promotion, control enqueue/edit/add-stage, repair insertion, and migration construction. Factory-shaped unclassified or contradictory orders have one fail-closed `factory_unclassified`/rejected behavior and can neither deadlock as missing data nor bypass the gate as non-factory. Ordinary non-factory orders remain out of scope.
- A factory implementation milestone cannot count as delivered without a committed schema-v1 record containing delivery, verification, and explicit external-provenance applicability data.
- A pre-PR blocked implementation can be recorded honestly without branch, PR URL, or target head; those fields are required only for delivered work or when they genuinely exist for blocked work. Empty strings, nulls, and sentinel URLs fail schema validation.
- Applicable external claims require their source and scope fields; not-applicable claims require a rationale and cannot carry a contradictory claim list.
- The pure schema validator and pure transition policy perform no I/O. Repository/locator reads, external resolution, CLI composition, and runtime enforcement are separately owned surfaces.
- Canonical reducer tests prove ingest `merge_completed` records only a merge fact and leaves the stage `merged`; only ingest `stage_completion_authorized` completes/advances it. Reducer logic performs no policy or external I/O.
- A denied pre-merge validation attempt emits no ingest `stage_completed`, starts no merge/enqueues no merge request, emits no ingest `merge_completed` or authorization, emits no loop completion, and leaves the stage in the specified retry/park state.
- Resolver unavailability creates durable evidence retry state with exact bounded backoff. Tests use injected time to prove no hot loop, no synthetic approval, fresh snapshot use, resume after allow, and control parking after the retry budget or changed denial class.
- Resolver unavailability after a landed merge leaves canonical state `merged`, emits only the `unverified` audit diagnostic plus retry mutation, retries fresh later, and never emits authorization, loop `stage.completed`, loop `order.completed`, or backlog `done` while unavailable.
- Approved pending-review state is versioned, canonical, and durable. `pending-review.json` is derived compatibility output rather than an authority, the in-memory map is rebuilt from canonical state, restart distinguishes never-approved from approved-but-not-yet-completed, the canonical pending-review reconciler resumes exactly once, fresh evidence is revalidated, and approval alone is never completion.
- Record-location integration tests cover active local worktree, remote sync branch, pending-review reference, already-merged branch-present, already-merged branch-missing, control-advance-after-kill, retained branch, deleted/missing branch, ambiguous candidates, branch-head versus writer-recorded commit, rebased merged record commit, merge head capture, physical-merge recovery, and containment proof.
- Locator copy-safety tests prove full locator payloads are stored only as versioned stage history, downstream payloads carry typed `LocatorRef`, stale/mismatched references fail structural validation, writer diagnostics are not persisted, and missing copied state cannot block legitimate completion.
- Ambiguous locators fail closed with ordered state assertions: no merge fact is invented, no authorization occurs, the original locator/pending state remains, and the diagnostic identifies ambiguity.
- State-machine table tests cover implementation retry, quality retry after permitted temporary `blocked`, implementation repair before quality after `missing_implementation_evidence`, required rework after `reject`, inserted recovery/decision stages, stale quality after implementation rework, and denial of `reflect` or final completion before a current `accept`.
- Implementation `blocked`, quality `blocked`, and quality `reject` each have retry/rework/abort/park/escalation/close-incomplete control behavior; none creates evidence bypass or marks the backlog item done.
- Denied pending-review approval produces a control error/audit denial and ordered assertions that ingest `stage_review_approved`, ingest `stage_completed`, merge enqueue/invocation, ingest `merge_completed`, authorization, and loop completion are all absent; pending review remains intact.
- Denied control advancement produces a control error/audit denial and ordered assertions that the active session was not killed, no locator was destroyed, no ingest `stage_completed` was emitted, and canonical stage/order state did not advance.
- Rejection, request-changes, and close-incomplete preserve negative-evidence refs before any destructive cleanup. Close-incomplete leaves completed stages untouched, cancels unfinished stages, marks the order cancelled, emits no loop `order.completed`, does not call backlog `done`, and preserves `refs/noodle/factory-evidence/...` through cleanup/GC.
- Migration tests prove active legacy orders at `factory-issue`, `quality`, and `reflect`, one untouched completed historical record, durable backfill success, transcript backfill denial, preservation of legacy blocked/reject outcomes, no rewrite of completed history, and admission-time migration after post-startup order construction.
- Migration/writer concurrency tests prove a running or adopted legacy writer is never concurrent with migration mutation: migration remains pending while the writer is active, completion cannot advance before migration, `stage_writer_exited` breaks the post-exit circular wait, dispatch is blocked with `factory_delivery_migration`, migration performs no direct record write or pipeline mutation while the writer owns the lineage, only the mutation executor can transition migration state, and restart after an in-progress crash is idempotent.
- Normal completion, manual control, pending-review approval, merge queue/direct merge, close-incomplete, and crash-recovery paths enforce the same result.
- Missing, malformed, stale, unavailable, ambiguous, unclassified, and legacy-only evidence fails closed with an actionable diagnostic and causes no new merge, successful loop `stage.completed`, loop `order.completed`, or backlog completion. A merge already complete before crash recovery is preserved as a merge fact, but recovery cannot authorize advancement without valid evidence.
- Event tests assert the exact ordered sequences for validation failure, merge failure, queued merge success/fact, post-merge denial/authorization, evidence retry, final advancement, approval/rejection/request-changes, control advancement, blocking `stage_message`, and close-incomplete defined above.
- Rollout tests prove one authoritative order: structural foundations, schema-v1 contract/writer instructions, active-order migration, then enforcement. The enforcement flag cannot be enabled in production until normal, control, and recovery gates all exist and migration is complete; test-only flag enablement does not create an intermediate bypass.
- Unrelated task pipelines and ordinary `stage_message` behavior remain unchanged.
- Tests exercise both allowed and denied paths end to end, including no successful loop `stage.completed`, loop `order.completed`, or backlog `done` on rejection or blocked evidence.

## Verification

For implementation, run focused package and loop tests first, then from `noodle/` run `go test ./...`, `go vet ./...`, `pnpm check`, and `pnpm build`. Integration tests must exercise a real temporary factory worktree and committed record, not just a parser fixture. Resolver tests must be hermetic fakes. Reducer/event tests must assert canonical state and event order across crash boundaries. Also verify that a non-factory order still advances under its existing `stage_message` rules.

## Design review status

This fourth revision addresses the third adversarial reject by closing concrete runtime implementability holes: durable applied-mutation evidence and complete writer ownership, explicit writer-exited lifecycle, capture-before-reference ordering, downstream dispatch blocking, scheduler topology amendment/replacement mutations, strict legacy-compatible projection mapping, canonical pending-review ownership, control/recovery enforcement parity, and one non-contradictory rollout order. It preserves the accepted merge/authorization split and honest blocked schema. A fresh cross-model adversarial review should run after this revision and before implementation.
