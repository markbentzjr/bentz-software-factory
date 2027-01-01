---
id: 01-factory-delivery-evidence
created: 2027-01-01
status: active
---

# Factory delivery evidence gate

## Context

The `factory-issue` stage writes a Markdown delivery record, then the `quality` stage appends its review and emits a `stage_message`. Noodle currently advances from stage completion without checking that the record contains either contribution. A later `reflect` stage may not have the earlier conversation, and `stage_message` is session-scoped. The durable audit record must therefore become the source of truth and advancement must validate it.

This revision replaces the contested exact-pipeline language with an explicit evidence state machine, separates pure validation from boundary resolution, defines record-location and repair ownership across crash/control states, and moves migration support ahead of enforcement.

## Scope

Included:

- Define and validate a versioned, machine-readable contract in the existing `factory/deliveries/<order-id>.md` file.
- Require implementation evidence and an explicit external-provenance applicability decision before an implementation milestone can count as delivered.
- Require a durable quality outcome before the quality milestone can count as reviewed; only a current `accept` authorizes `reflect` or final completion.
- Apply the same gate to normal completion, manual advancement, pending-review approval, merge completion, and crash recovery.
- Define resolver, record-locator, migration/backfill, repair-ownership, blocked/rejected outcomes, and exact event ordering.
- Fail closed for factory orders with absent, malformed, stale, unavailable, or incomplete records.

Explicitly excluded:

- Persisting screenshots, probe logs, and other temporary artifacts. That is backlog item 2. This plan requires durable references for gate-critical claims but does not add an artifact store.
- Changing quality-review judgment criteria, GitHub merge policy, or the meaning of `stage_message` for non-factory orders.
- Retroactively inventing evidence or review outcomes for completed historical deliveries.
- Any production implementation in this planning PR.

## Durable record contract

Keep one Markdown file as the canonical record. Add strict YAML frontmatter under a versioned `factory_delivery` key; keep detailed review notes in the existing Markdown sections. Do not create a second authoritative sidecar.

Required implementation fields:

- `schema_version: 1` and matching `order_id`.
- Issue URL, target repository URL, implementation branch, pull-request URL, and target PR head commit observed by the implementation writer.
- `implementation.status` set to `delivered` or `blocked`, plus blocker details and the next useful action when blocked.
- At least one verification entry for a delivered implementation with the exact command or check, its result, and a durable evidence reference, such as a target-repository path at the recorded commit, CI run, or committed fixture. A bare claim such as "tests passed" or a `%TEMP%` path is not evidence. A blocked implementation records the evidence that does exist; it is not required to invent successful verification.
- `external_provenance.applicability` set to `applicable` or `not_applicable`, with a rationale in either case.
- When applicable, one or more claim records with exact authoritative URL, verification date or durable capture, scoped object, claim, what the source establishes, and any conflict resolution needed.
- Optional `migration` provenance when a field was backfilled: actor/control path, timestamp, reason, and durable source references. Transcripts and `stage_message` payloads are not durable sources.

Required quality fields:

- All implementation and provenance fields above remain valid.
- A non-empty `## Quality Review` section and structured `quality_review` fields for verdict (`accept`, `reject`, or `blocked`), reviewer, review date, reviewed PR head, and concise evidence summary.
- `quality_review.reviewed_head` must match both the implementation-record target PR head and the resolver-observed current PR head for an `accept` to be current. Only a current `accept` authorizes `reflect` or final completion. `reject` and `blocked` are durable control outcomes, not successful evidence.
- Existing quality details remain in the Markdown body, including acceptance assessment, verification/check classification, adjacent-PR assessment, and concerns.

Schema version 1 has **no override field and no override path**. Abort, requeue, park, escalation, and close-incomplete are explicit control decisions and never mutate a `reject`/`blocked` outcome into an `accept`.

## Validation architecture

Validation has three separate layers:

1. **Pure schema validation.** Input is the committed Markdown bytes and expected order identity. Output is a typed record plus ordered field issues. It checks presence, shape, version, unknown keys, contradictory values, date/URL formats, conditional provenance, and internal consistency. It performs no filesystem, git, GitHub, network, loop, or scheduler I/O.
2. **Boundary resolution.** Input is the typed record, the record locator, and resolver context containing the target repository coordinates, PR reference, expected head, and evidence references. Output is a timestamped `ResolutionSnapshot` containing the observed PR head, per-reference resolution results, resolver identity/version, and the record revision observed. Per-reference results are typed as `resolved`, `missing`, `inaccessible`, `unsupported`, or `unverified`, with detail. Resolver-level failures are typed as `network_unavailable`, `authentication_unavailable`, `rate_limited`, `git_unavailable`, or `resolver_error`.
3. **Pure transition policy.** Input is stage history, current transition, typed record, locator status, and resolution snapshot. Output is `allow`, `repair_required`, `park_for_decision`, or `unverified`, plus ordered issues. It performs no I/O and never calls the resolver itself.

Network or GitHub unavailability is not malformed evidence and not a quality rejection. It is `unverified`: the transition is not allowed, the stage is preserved for scheduler-controlled retry, and every resume, approval, control retry, or reconciliation revalidates against a fresh snapshot. The existing non-destructive review-parked state may hold the stage, but an `unverified` park reason must not require human approval before retry. A snapshot may be used only within the transition attempt that produced it; it is not durable proof of a later head.

Hermetic tests use a fake resolver. Required cases are current head, stale head, missing reference, inaccessible reference, unsupported reference, per-reference unverified, resolver network failure, and proof that pure schema/policy tests perform no I/O.

## Factory-order evidence state machine

The required milestone order is implementation delivery before quality acceptance before reflection/final completion. It is not an adjacency requirement and not a literal one-shot `factory-issue -> quality -> reflect` pipeline.

Stage classes:

- **Implementation stages** write or repair implementation/provenance evidence. `factory-issue` is the initial implementation stage; a repeated `factory-issue` or explicitly inserted implementation-rework stage is legal.
- **Quality stages** write quality outcomes. Repeated quality stages are legal.
- **Reflection stages** are `reflect` stages. They may run only while a current quality `accept` exists.
- **Recovery/decision stages** are scheduler-inserted non-milestone stages such as repair, oops, or decision stages. They may appear between milestones, may repair state, and may decide retry/abort/park/close-incomplete, but they cannot satisfy implementation or quality evidence by themselves.

Transition ownership is explicit. The loop owns gate enforcement and emits no successful completion unless policy allows it. Implementation stages own implementation/provenance evidence transitions. Quality stages own quality-outcome transitions. Scheduler/control owns recovery/decision insertion, retry/requeue/abort/park/escalation, and completion without backlog `done`. Reflection stages own no evidence mutation.

Milestone rules:

1. The implementation milestone is current only when the most recent implementation/rework stage for the current PR lineage produced a schema-valid `delivered` record and the resolver-observed PR head still equals the implementation-record target head. An earlier delivery does not survive a later `blocked`, failed, externally advanced, or otherwise stale implementation/rework outcome.
2. A quality `accept` is current only when its `reviewed_head` equals the implementation-record target head and the resolver-observed current PR head, and no implementation/rework stage completed after that review.
3. Any later implementation or rework completion invalidates earlier quality outcomes for authorization purposes. A quality `reject` requires implementation/rework before another quality pass. A quality `blocked` may retry quality directly when the blocker was temporary; if the blocker is missing implementation evidence, repair implementation first.
4. Recovery/decision stages may be inserted before or after repeated implementation or quality stages without violating milestone order.
5. `reflect` and final order completion are denied until the policy sees a current `accept` in the committed record. A stale, missing, rejected, blocked, or unverifiable outcome is insufficient.
6. Repeating `reflect` or inserting recovery after `reflect` does not remove the requirement that final completion recheck the current accept.

Blocked and rejected control state machine:

| Evidence state | Meaning | Legal control decisions | Prohibited result |
| --- | --- | --- | --- |
| implementation `blocked` | Required input, external dependency, or human-only step prevents delivery | Retry implementation after the blocker clears; insert rework; abort the order; park for human/decision input; complete the factory order without backlog `done` (close-incomplete) | No quality milestone, no `reflect`, no successful order completion, no backlog `done` |
| quality `reject` | Reviewer substantively rejected the delivered PR | Insert/complete implementation rework, then a new quality pass; abort; park; complete without backlog `done` (close-incomplete) | No direct `reflect`, no backlog `done`, no editing the reject into accept |
| quality `blocked` | Reviewer could not obtain or evaluate required evidence | Retry quality when evidence becomes available; repair implementation evidence when that is the blocker; escalate/park; abort or complete without backlog `done` (close-incomplete) | No acceptance by default, no `reflect`, no backlog `done` |

These decisions are controls over workflow disposition. None is an evidence override. Close-incomplete means the factory workflow can stop consuming work while explicitly recording that the backlog item was not completed. It uses cancel/skip-style terminal control rather than `advanceAndPersist`: unfinished stages are cancelled or abandoned, no loop `order.completed` is emitted, and the backlog `done` adapter is not called.

Schema-valid negative outcomes are committed evidence. The gate and control plane must retain their branch or sync ref until rework, escalation, or close-incomplete disposition is recorded; close-incomplete must not delete that ref. A cleanup path that would destroy the only copy of a `reject`/`blocked` record is invalid.

## Authoritative record locator and repair ownership

The gate reads committed content, never an event payload, transcript, uncommitted file, or mutable primary checkout. Every completion, park, merge, and control path must preserve a typed record locator before destroying or synthesizing cook state. The locator names the record path, order/stage, local worktree name/path, local branch, remote sync branch when present, merge mode, record commit, and the factory merge commit once known.

Resolution is deterministic, not a search for any convenient file. Precedence is: the confirmed merged factory mainline commit for the current stage's record lineage first; then the live locator for an active local worktree; then the locator persisted in pending-review metadata; then the remote sync branch named by merge/session metadata; then exactly one unambiguous retained unmerged branch; otherwise missing or ambiguous. An older merged record from a prior stage never outranks an unmerged current-stage update. Control advancement is not a separate source. It must snapshot and validate the applicable locator before killing the active session.

| Runtime state | Authoritative read | Durable repair location and owner |
| --- | --- | --- |
| Active local worktree branch | Record at the active worktree branch head, refreshed from the live cook locator | Owning stage or its repair/rework stage commits to the same branch/worktree |
| Remote sync branch | Record at the sync branch head named in session/merge metadata | Owning repair stage commits and pushes to the same sync branch through the runtime sync path |
| Pending review | Record at the locator persisted in pending-review metadata, including any sync branch | Validation-failure repair stage commits to that same lineage before approval |
| Retained unmerged branch | Record at that branch head only when it is the single candidate matching the preserved order/stage locator | Owning repair stage recreates a repair worktree from that branch; never uses the dirty primary checkout |
| Already merged, branch retained | Record content at the preserved record commit after proving that commit is contained in factory mainline, or at the preserved merge commit when the record commit is unavailable; the retained branch is diagnostic and must not outrank mainline | Repair is a new follow-up factory branch based on mainline; never rewrite the merged branch or history |
| Already merged, branch missing | Record content at the preserved record commit after proving that commit is contained in factory mainline, or at the preserved merge commit when the record commit is unavailable | Same follow-up branch repair path; absence of the original worktree is not fatal |
| Control advance after kill | Locator snapshotted and validated before the active session is killed; the synthetic cook reuses it | Repair uses the same pre-merge lineage if validation failed, or post-merge follow-up rules if the merge already landed |
| Deleted/missing branch before merge | No authoritative readable/mergeable record; return typed `record_unavailable` | No completion. Scheduler/control may requeue reconstruction from durable sources, abort, park, or close incomplete |

If candidates disagree, resolution fails closed as ambiguous instead of guessing. If the original worktree is gone after a merge, validation reads the preserved merged/record commit and repair ownership belongs to a follow-up validation-repair stage. If it is gone before merge, no repair can honestly preserve that lineage; only requeue/reconstruction or non-completion controls are legal.

Repair ownership matrix:

| Field or failure | Initial writer | Repair owner | Explicitly not allowed |
| --- | --- | --- | --- |
| implementation identity, status, verification | `factory-issue` / implementation rework stage | implementation repair/rework stage | quality rewriting implementation claims |
| external provenance | `factory-issue` / implementation rework stage | implementation repair/rework stage | quality inventing source provenance |
| quality verdict/review metadata | quality stage | quality retry/repair stage | implementation changing reviewer verdict |
| schema syntax/version/order identity | original section owner when identifiable; otherwise migration/repair control stage | same owner | reflect or scheduler editing evidence content |
| migration backfill | migration/repair control stage using durable inputs | migration/repair control stage | transcript or `stage_message` backfill |

Before yielding, implementation and quality writers run `noodle factory-delivery validate <order-id> --stage <task-key>` or the shared helper behind that command. The check validates pure schema fields, confirms the record commit is at the writer's branch/sync head, and reports unresolved external references without letting the writer self-certify policy success.

## Event ordering

Two event planes remain distinct:

- Canonical ingest events use snake_case. In particular, `ingest.EventStageCompleted` (`stage_completed`) means the stage execution reached the merge lifecycle. When `mergeable` is true it is not yet successful advancement; it moves the stage to merging. When `mergeable` is false it can complete the stage in canonical state.
- Loop lifecycle events use dot names. `event.LoopEventStageCompleted` (`stage.completed`) is emitted only from `advanceAndPersist` after canonical advancement. `event.LoopEventOrderCompleted` (`order.completed`) is the successful order-completion signal that precedes backlog completion side effects.

The plan adds one loop audit event type, `factory.delivery_gate_denied`, carrying order, stage, record locator, denial class, and ordered validation/resolution issue codes. Denial classes are `validation_failure` for malformed/stale/missing evidence, `unverified` for resolver or locator unavailability, and `control_required` for schema-valid implementation `blocked`, quality `reject`, or quality `blocked`. The event is diagnostic; canonical state changes still occur through existing ingest events.

Required ordered sequences:

| Case | Required ordering |
| --- | --- |
| validation failure before merge | loop `factory.delivery_gate_denied` with class `validation_failure` or `unverified` -> ingest `stage_review_parked` with validation reason; no ingest `stage_completed`, no ingest `merge_completed`, no loop `stage.completed`, no loop `order.completed` for that attempt |
| schema-valid negative outcome | loop `factory.delivery_gate_denied` with class `control_required` -> ingest `stage_review_parked` with the blocked/rejected outcome reference; no ingest `stage_completed`, no ingest `merge_completed`, no loop `stage.completed`, no loop `order.completed` for that attempt |
| merge failure after validation passed | ingest `stage_completed` (`mergeable: true`) -> ingest `merge_failed` -> either ingest `stage_review_parked` for conflict review or ingest `stage_failed` for terminal failure; no ingest `merge_completed`, no loop `stage.completed`, no loop `order.completed` |
| queued merge success | ingest `stage_completed` (`mergeable: true`) -> ingest `merge_completed` -> loop `stage.completed`; if this is the final stage, loop `order.completed` follows `stage.completed` |
| final advancement without merge | ingest `stage_completed` (`mergeable: false`) -> loop `stage.completed` -> loop `order.completed` when final |
| final advancement with merge | ingest `stage_completed` (`mergeable: true`) -> ingest `merge_completed` -> loop `stage.completed` -> loop `order.completed` |

Tests assert ordered sequences, not just presence or absence. Because canonical ingest events and loop lifecycle events use separate streams, ordered-event tests must use an in-process ordered emission harness rather than comparing unrelated sequence numbers. Non-conflicting merge failures are normalized so `merge_failed` is always emitted before terminal failure or review parking. Events emitted before a crash or before an earlier transition attempt are historical context; ordered-event assertions start at the current validation/merge attempt and must still prove no new successful loop completion after a denial.

## Compatibility and migration

Migration support lands before the first enforcement phase. Enforcement is not enabled merely because schema validation exists. Migration runs during startup/control reconciliation before the affected legacy stage is redispatched; a running legacy stage must first be parked or otherwise serialized so the migration owner and stage writer never commit to the same record lineage concurrently.

- Do not retain a permissive legacy Markdown parser or silently infer fields from `stage_message`.
- Completed historical records remain unchanged and are not re-reviewed solely to add frontmatter.
- Active legacy orders at `factory-issue` keep the current stage status and must write schema version 1 before they can advance. Migration does not reset or complete that stage.
- Active legacy orders at `quality` keep quality active only long enough for the migration/repair owner to commit implementation/provenance backfill from durable inputs into the current quality lineage; quality must still write its own structured outcome before it can count. If implementation evidence cannot be established durably, migration inserts a pending implementation repair/rework stage immediately before quality and marks quality pending. It does not fabricate evidence or alter the completed implementation stage.
- Active legacy orders at `reflect` receive a new pending quality retry immediately before `reflect`; downstream `reflect` is reset to pending if it had started. The already-completed legacy quality stage is not rewritten. If durable quality evidence exists, the retry may validate and reuse it; otherwise it reruns quality.
- Migration backfill input must name the order, source record path and commit, source PR/revision metadata, each migrated field, durable evidence references, actor/control path, reason, and timestamp. A backfill whose source is a transcript, ephemeral event, or unsupported claim is denied.
- Migration never rewrites completed historical stage state or merged history. It adds repair/retry stages or new follow-up commits.

## Design choices

Three approaches were considered:

1. **Chosen: versioned YAML frontmatter in the current Markdown record.** It keeps one durable file, uses the YAML library already in Noodle, preserves the readable narrative, and gives the runtime a strict boundary to validate.
2. **JSON sidecar plus Markdown report.** This is easy to parse, but creates two files that can disagree and complicates atomic updates.
3. **Validate Markdown headings or skill instructions only.** This is easy to introduce, but headings and prompts cannot reliably enforce typed applicability, verdicts, state-machine currency, or revision matching. It does not meet the structural requirement.

A pure validator alone was rejected because it cannot resolve external PR heads or references. A resolver-only design was rejected because network state would leak into policy and make tests non-deterministic. The chosen boundary split keeps policy pure and makes unavailability explicit.

## Constraints and principles

- Keep validation at boundaries and keep schema/policy logic pure. Apply [[principles/boundary-discipline]] and [[principles/encode-lessons-in-structure]].
- Validate before merge and again at the shared advancement boundary so manual and recovery paths cannot skip checks. Apply [[principles/prove-it-works]] and [[principles/serialize-shared-state-mutations]].
- Migrate active callers before enforcement rather than preserving legacy fallbacks. Apply [[principles/migrate-callers-then-delete-legacy-apis]] and [[principles/redesign-from-first-principles]].
- Preserve legitimate retry/recovery paths without blocking forever on a human. Apply [[principles/outcome-oriented-execution]] and [[principles/never-block-on-the-human]].
- Prefer the small canonical record over a parallel artifact system. Apply [[principles/subtract-before-you-add]] and [[principles/foundational-thinking]].
- Noodle already depends on `gopkg.in/yaml.v3`. Preserve Windows path behavior and avoid assuming a Unix-only shell.

## Applicable skills

Implementers should use `go-best-practices` and `testing` for the Go gate and test work, `skill-creator` for changes to the `factory-issue` and `quality` skills, and `quality` to review the completed implementation. Use `plan` only if the accepted scope changes enough to require replanning.

## Phases

1. [[plans/01-factory-delivery-evidence/phase-01-record-contract]]
2. [[plans/01-factory-delivery-evidence/phase-02-stage-writers]]
3. [[plans/01-factory-delivery-evidence/phase-03-stage-policy]]
4. [[plans/01-factory-delivery-evidence/phase-04-resolution-boundary]]
5. [[plans/01-factory-delivery-evidence/phase-05-record-locator]]
6. [[plans/01-factory-delivery-evidence/phase-06-migration-backfill]]
7. [[plans/01-factory-delivery-evidence/phase-07-normal-completion-gate]]
8. [[plans/01-factory-delivery-evidence/phase-08-control-path-gate]]
9. [[plans/01-factory-delivery-evidence/phase-09-recovery-gate]]
10. [[plans/01-factory-delivery-evidence/phase-10-rollout-and-end-to-end-proof]]

Phase 1 establishes the pure contract. Phases 2 and 3 depend on phase 1 and may proceed in parallel because they touch disjoint areas. Phase 4 depends on phase 1. Phase 5 depends on phases 1-4. Phase 6 depends on phase 5 and must complete before enforcement. Phase 7 depends on phases 1-6. Phases 8 and 9 depend on phase 7 and may proceed independently. Phase 10 depends on all prior phases.

## Acceptance criteria

- A factory implementation milestone cannot count as delivered without a committed schema-v1 record containing delivery, verification, and explicit external-provenance applicability data.
- Applicable external claims require their source and scope fields; not-applicable claims require a rationale and cannot carry a contradictory claim list.
- The pure schema validator and pure transition policy perform no I/O. Boundary resolution is explicit, typed, fakeable, and revalidated on every transition attempt.
- External resolution unavailability produces `unverified`, not malformed evidence, rejection, or success.
- Record-location integration tests cover active local worktree, remote sync branch, pending-review metadata, already-merged branch-present, already-merged branch-missing, control-advance-after-kill, retained branch, deleted/missing branch, and ambiguous candidates.
- State-machine table tests cover implementation retry, quality retry after `blocked`, rework before a second quality pass after `reject`, inserted recovery/decision stages, stale quality after implementation rework, and denial of `reflect` or final completion before a current `accept`.
- Implementation `blocked`, quality `blocked`, and quality `reject` each have retry/rework/abort/park/close-incomplete control behavior; none creates evidence bypass or marks the backlog item done.
- Schema v1 exposes no override. Abort, requeue, escalation, park, and close-incomplete remain explicit non-completion controls.
- Missing, malformed, stale, unavailable, and legacy-only evidence fails closed with an actionable diagnostic and causes no new merge, successful loop `stage.completed`, loop `order.completed`, or backlog completion. A merge already complete before crash recovery is preserved, but recovery cannot advance the order without valid evidence.
- Event tests assert the exact ordered sequences for validation failure, merge failure, queued merge success, and final advancement defined above.
- Migration tests cover active legacy orders at `factory-issue`, `quality`, and `reflect`, one untouched completed historical record, durable backfill success, transcript backfill denial, and no rewrite of completed history.
- Normal completion, manual control, pending-review approval, merge queue, and crash-recovery paths enforce the same result.
- Unrelated task pipelines and ordinary `stage_message` behavior remain unchanged.
- Tests exercise both allowed and denied paths end to end, including no successful loop `stage.completed`, loop `order.completed`, or backlog `done` on rejection or blocked evidence.

## Verification

For implementation, run focused package and loop tests first, then from `noodle/` run `go test ./...`, `go vet ./...`, `pnpm check`, and `pnpm build`. Integration tests must exercise a real temporary factory worktree and committed record, not just a parser fixture. Resolver tests must be hermetic fakes. Also verify that a non-factory order still advances under its existing `stage_message` rules.

## Design review status

The contested review findings are addressed by the explicit state machine, resolver boundary, locator/repair rules, blocked-outcome controls, no-override contract, event ordering, migration-before-enforcement sequencing, and ownership matrix above. A fresh cross-model adversarial review should run after this revision and before implementation.
