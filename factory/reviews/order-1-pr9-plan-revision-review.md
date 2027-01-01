# Adversarial review: order-1 PR #9 revised factory-delivery-evidence plan

- Review date: 2027-01-01
- Review target: draft PR #9, branch `recovery/order-1-factory-delivery-evidence-plan`, head `539990427e0f851be20151776934719d78719d04` (`5399904`)
- Revision reviewed: `f3fdc5e86..5399904` plus the full documentation-only PR diff
- Review mode: non-merging adversarial plan review; no implementation performed
- Primary reviewed files: `brain/plans/01-factory-delivery-evidence/overview.md` and phases 01-10
- Existing runtime evidence checked: `noodle/loop/cook_completion.go`, `noodle/loop/control_scheduler.go`, `noodle/loop/control_review.go`, `noodle/loop/merge_cycle.go`, `noodle/internal/reducer/reducer.go`, and `noodle/internal/state/state.go`

## Reviewer execution note

Brain principles were loaded before review, including boundary discipline, foundational thinking, redesign from first principles, prove it works, serialize shared-state mutations, subtract before you add, and outcome-oriented execution. The diff is large, so three lenses were used: Skeptic, Architect, and Minimalist.

The skill's hard constraint was to run reviewers through `codex exec` or `claude -p`. That constraint could not be satisfied in this environment: the earlier `codex exec` attempts failed authentication with the available OpenAI key, and no usable `claude` CLI was available. The three completed reviewer outputs therefore came from `opencode run -m opencode/big-pickle`, an independent non-SWE reviewer path rather than the exact CLI named by the skill. This is a methodology deviation and is disclosed rather than silently treated as compliant. All three lenses did produce usable cross-model outputs; the first Architect exploration stalled, so a self-contained inline-plan rerun produced the final Architect output.

## Intent

Revise the contested factory-delivery-evidence plan into an implementation-ready, documentation-only design. The intended design makes committed factory delivery records the durable source of truth, prevents false backlog completion when implementation or quality evidence is missing, blocked, rejected, stale, malformed, or unavailable, preserves legitimate retry/rework/recovery/control paths, migrates active legacy orders before enforcement, and avoids scope creep into backlog item 2's artifact-store work.

## Verdict: REJECT

The revision substantially improves the conceptual design and closes the explicit no-override question, but high-severity implementation blockers remain with reviewer consensus: the post-merge revalidation model conflicts with the canonical reducer, migration has no executable enforcement/serialization owner, close-incomplete and related control exits are not operationalized, factory stage classification is undefined, and the blocked-implementation schema still requires fields that may not honestly exist. The plan should be revised again before implementation.

## Prior-finding closure matrix

| Prior finding | Status | Evidence |
| --- | --- | --- |
| Legal factory-order state machine | **Partially closed** | `overview.md:70-88` correctly replaces exact adjacency with milestones and allows retries/recovery stages, but no authoritative mapping from actual task keys/stage metadata to implementation/quality/reflection/recovery classes is defined. |
| Split pure policy from boundary resolution | **Mostly closed** | `overview.md:58-66` and phases 3-4 define the right pure/boundary split. Residual ambiguity remains around the shared writer helper/CLI because it combines schema, commit-head, and external-reference checks without naming the implementation surface. |
| Complete record-locator resolution | **Partially closed** | `overview.md:104-119` covers the important states, and `phase-05-record-locator.md:17-19` names locator types. However persisted state and merge events currently lack enough metadata, and branch-head versus pinned-commit read semantics remain underspecified. |
| Blocked/reject semantics cannot falsely complete backlog items | **Partially closed** | `overview.md:90-100` states the right negative-outcome rules, but blocked schema fields, control exits, and cleanup/ref-preservation behavior are not implementable as written. |
| Unambiguous no-override or explicit override contract | **Closed** | `overview.md:54` and `phase-08-control-path-gate.md:17-18` clearly prohibit override fields/paths and require explicit non-completion controls. |
| Exact event ordering | **Partially closed** | `overview.md:135-153` names useful sequences, but the design does not reconcile post-merge revalidation with canonical reducer semantics and omits important control/review/stage-message/crash interleavings. |
| Migration before enforcement or feature-flagged enforcement | **Open/partial** | `overview.md:157-165` states migration before enforcement, but `phase-06-migration-backfill.md:11-13` only adds a planner/tests/control insertion operation; no startup, reconciliation, dispatch-gate, lock, or serialization owner is assigned. |
| Writer/repair ownership | **Mostly closed** | `overview.md:121-131` is a real improvement. The remaining gaps are the missing validation-command implementation surface and the undefined migration/repair control-stage machinery. |

## Findings

1. **High — Post-merge revalidation cannot prevent canonical completion under the current reducer.**

   `overview.md:137-151` correctly explains that ingest `stage_completed` with `mergeable: true` is only the merge lifecycle, while ingest `merge_completed` precedes loop `stage.completed`. Phase 7 nevertheless requires the gate to “revalidate in the common advancement function” (`phase-07-normal-completion-gate.md:11`), and phase 9 applies the same idea to queued merge completion (`phase-09-recovery-gate.md:11`). In current code, ingest `merge_completed` is reduced synchronously into `StageCompleted`, clears merge recovery, deletes pending review, and can mark the order `OrderCompleted` before `drainMergeResults` calls `advanceAndPersist` (`noodle/internal/reducer/reducer.go:532-566`, `noodle/loop/merge_cycle.go:28-35`). `advanceAndPersist` only then emits loop `stage.completed` and possibly loop `order.completed` (`noodle/loop/cook_completion.go:286-315`). If the post-merge snapshot is stale/unavailable, suppressing the loop events does not undo the canonical stage/order completion. That corrupts restart state and violates the plan's own claim that recovery cannot advance without valid evidence.

   - Lens: Skeptic + Architect, corroborated by lead source inspection
   - Principle: foundational-thinking; serialize-shared-state-mutations; prove-it-works
   - Recommendation: choose and specify one canonical architecture. Either change the canonical transition so merge completion records the merge fact without completing/advancing a factory stage until policy allows it, or make the pre-merge validation snapshot binding and explicitly remove post-merge validation as a completion gate. Do not leave a “validate later” requirement that the reducer has already made too late.

2. **High — Migration-before-enforcement still has no executable owner, hook, or serialization mechanism.**

   The overview says migration runs during startup/control reconciliation before affected legacy stages are redispatched and that running legacy stages must be parked or serialized (`overview.md:157`). Phase 6 only adds `factorydelivery/migration.go`, migration tests, and a `control_orders.go` operation that inserts repair/retry stages (`phase-06-migration-backfill.md:11-13`). No phase owns the startup/reconcile invocation, dispatch gate, lock/CAS, stage claim, or state transition that prevents a running writer and migration owner from committing to the same record lineage concurrently. “Migration support lands before enforcement” is therefore a sequencing intention, not an enforceable implementation plan.

   - Lens: Architect + Minimalist + Skeptic
   - Principle: serialize-shared-state-mutations; foundational-thinking; redesign-from-first-principles
   - Recommendation: add an explicit runtime-integration section/phase that names the exact startup/reconcile/dispatch files to change, the serialization primitive, the active-legacy-order detection rule, the user/control-visible state, and crash behavior. Acceptance should prove a running legacy writer cannot race migration.

3. **High — Close-incomplete and the other non-completion control exits are not operationalized, and existing cleanup can destroy the negative-evidence lineage.**

   The plan depends on retry, rework, abort, park, escalation, and close-incomplete (`overview.md:94-100`; `phase-08-control-path-gate.md:18`). Yet it does not define the concrete control command/API, actor audit, event sequence, terminal stage/order status, cancellation versus abandonment rule, or cleanup behavior. Existing `controlAdvance` force-kills the active session before emitting ingest `stage_completed` and advancing (`noodle/loop/control_scheduler.go:21-65`); existing `controlReject` force-cleans the pending worktree before recording rejection (`noodle/loop/control_review.go:77-120`). The plan says a cleanup path that would destroy the only copy of a `reject`/`blocked` record is invalid (`overview.md:100`), but no phase owns auditing or changing these existing cleanup/GC paths.

   - Lens: Skeptic + Minimalist + Architect
   - Principle: boundary-discipline; foundational-thinking; outcome-oriented-execution
   - Recommendation: define the exact control-state machine and command surface before implementation. Specify whether close-incomplete maps to cancel, skip, or a new terminal disposition; which events are emitted; what happens to unfinished stages; how actor/reason are audited; and how refs/worktrees are preserved. Include existing `controlReject`, worktree cleanup, and any GC/prune paths in scope.

4. **High — The policy cannot identify factory stage classes from the real order model.**

   The state machine depends on implementation, quality, reflection, and recovery/decision classes (`overview.md:72-88`), but phase 3 defines policy inputs only as current task key, proposed next task, stage history, and completion status (`phase-03-stage-policy.md:11-18`). No phase defines the authoritative mapping from task key, skill, order type, or metadata to those classes, nor how scheduler-inserted implementation-rework/repair stages are recognized. Existing factory orders are assembled from arbitrary task keys/skills rather than a typed factory-stage enum. A misnamed rework stage could bypass the gate; a misclassified recovery stage could deadlock an order.

   - Lens: Skeptic + Minimalist
   - Principle: foundational-thinking; boundary-discipline
   - Recommendation: add a typed stage-class field or an explicit deterministic classifier owned by the factory-order construction path. Define exact mappings for `factory-issue`, repeated implementation, implementation repair/rework, quality, quality retry, reflect, and scheduler recovery/decision stages; table-test unknown and misnamed stages fail closed or are out of scope intentionally.

5. **High — A pre-PR blocked implementation cannot honestly satisfy the required implementation schema.**

   The schema requires issue URL, target repository URL, implementation branch, pull-request URL, and target PR head commit (`overview.md:40`) while allowing `implementation.status: blocked` (`overview.md:41`). Verification is correctly conditionalized for blocked work (`overview.md:42`), but branch/PR/head are not. Yet the blocked state explicitly includes required input, external dependency, or human-only steps that prevent delivery (`overview.md:94`), which can occur before a branch or PR exists. Such a record must either fabricate a PR/head, use an unspecified sentinel, or fail schema validation forever.

   - Lens: Skeptic
   - Principle: prove-it-works; outcome-oriented-execution
   - Recommendation: make implementation branch, PR URL, and target head conditionally required for `delivered`, and define the minimum honest blocked evidence: blocker class, detail, next action, partial work location if any, and whether no-branch/no-PR is represented by absent fields or explicit null-like values. Align schema, policy, examples, and tests.

6. **Medium — Record-locator persistence and read semantics remain underspecified at the implementation boundary.**

   Phase 5 usefully names `RecordLocator`, `LocatedRecord`, and `LocationFailure` (`phase-05-record-locator.md:17-19`), but current durable state has no typed locator in `PendingReviewNode` and only worktree/mode/branch in `MergeRecoveryNode` (`noodle/internal/state/state.go:134-157`). Merge completion events carry only order and stage index (`noodle/loop/merge_cycle.go:28-31`), not a merge commit or record commit. The plan also alternates between reading “branch head” for active/sync/retained branches and reading the preserved record/merge commit after merge (`overview.md:110-116`) without stating how the writer's record commit, later branch head, and resolver-observed record revision relate. “Factory mainline” and the containment proof are likewise undefined.

   - Lens: Skeptic + Architect
   - Principle: boundary-discipline; serialize-shared-state-mutations
   - Recommendation: specify the exact persisted locator schema and when each field is captured. Define whether validation reads the current branch head, the writer-recorded record commit, or both; how later commits affect freshness; how merge commit SHA is captured; what counts as factory mainline; and exactly how containment is proven.

7. **Medium — The writer validation command/helper has no implementation owner and blurs the pure/boundary split.**

   Writers are told to run `noodle factory-delivery validate <order-id> --stage <task-key>` (`overview.md:131`; `phase-02-stage-writers.md:19`), but no current root command exists and no phase adds the CLI command surface. Phase 1 puts the “shared pre-yield validation helper” in `factorydelivery/record.go` while also requiring that validator to remain independent of filesystem, git, network, loop, and scheduler types (`phase-01-record-contract.md:11,22`). The helper can compose pure schema validation with boundary checks, but that composition is not the pure record validator and needs a separate owner.

   - Lens: Architect + Minimalist
   - Principle: boundary-discipline; subtract-before-you-add
   - Recommendation: name the CLI implementation file/package and split the surfaces: pure schema validation on bytes/identity, locator/git validation at the repository boundary, and external resolution behind the resolver interface. Keep the writer check as a composition, not as part of the pure validator.

8. **Medium — Event-order requirements omit important control, review, stage-message, and crash interleavings.**

   The ordered table covers validation failure, negative outcomes, merge failure, and success (`overview.md:142-153`), but not gate denial during pending-review approval, rejection/request-changes, control advancement, or blocking `stage_message`. Current normal completion processes blocking `stage_message` and parks before any gate (`noodle/loop/cook_completion.go:126-179`), while control approval emits ingest `stage_review_approved` before ingest `stage_completed` (`noodle/loop/control_review.go:37-47`). The plan also relies on an in-process ordered harness across separate loop and ingest streams (`overview.md:153`) without defining crash-interleaving semantics between audit and canonical events.

   - Lens: Skeptic + Architect
   - Principle: prove-it-works; serialize-shared-state-mutations
   - Recommendation: extend the ordering table to approval/rejection/request-changes/control advance/stage-message paths, specify denial-before-side-effect rules for each, and define what is durable and recoverable if a crash occurs between audit and canonical emissions.

9. **Medium — Acceptance criteria still do not prove several critical negative paths.**

   Phase 10 has strong breadth (`phase-10-rollout-and-end-to-end-proof.md:26-32`), but the plan does not explicitly require tests for denied pending-review approval, denied control advancement, no merge enqueue after pre-merge denial, resolver unavailability after a merge has already landed, ambiguous post-merge locators, close-incomplete ref preservation, or migration/writer concurrency. Broad statements such as driving the complete temporary-worktree pipeline are not enough to prove those cases.

   - Lens: Skeptic
   - Principle: prove-it-works
   - Recommendation: convert the critical negative paths above into explicit acceptance bullets and ordered-event/state assertions, including what canonical state must remain after each denial.

10. **Low — “Temporary” quality blocker classification is undefined.**

   The state machine permits direct quality retry when a quality blocker was temporary but requires implementation repair when the blocker is missing implementation evidence (`overview.md:85`). No schema field, policy input, or control-disposition reason defines who classifies temporary versus evidence-missing. Different operators or scheduler runs could choose retry loops versus unnecessary rework.

   - Lens: Architect
   - Principle: boundary-discipline; outcome-oriented-execution
   - Recommendation: add a typed blocker class/reason or require the quality writer/control operator to record the basis for direct retry versus implementation repair.

## What went well

- The revision directly answers the prior pipeline objection: milestone order, repeated implementation/quality stages, and inserted recovery/decision stages are explicitly legal rather than forcing exact adjacency.
- The no-override contract is now unambiguous. Negative outcomes are durable inputs to control decisions rather than mutable evidence.
- The pure schema / boundary resolver / pure policy separation is the right structural direction, and typed `unverified` semantics correctly distinguish external unavailability from malformed evidence or rejection.
- The locator and repair-ownership matrices cover the right hard cases conceptually: active worktree, remote sync, pending review, retained branch, already merged, branch missing, control-advance-after-kill, and deleted pre-merge lineage.
- No direct scope creep into backlog item 2 was found. The plan explicitly excludes persisting screenshots/probe logs/artifact storage and limits itself to durable references.

## Lead judgment

| Finding/reviewer claim | Decision | Rationale |
| --- | --- | --- |
| 1. Post-merge revalidation versus canonical reducer | **Accept** | This is a root architectural contradiction, not a minor sequencing detail. Canonical state can already be complete before the proposed late gate runs. |
| 2. Migration lacks runtime owner/serialization | **Accept** | All three reviewers independently identified this; phase 6 does not wire migration into startup/reconcile/dispatch. |
| 3. Close-incomplete/control exits undefined and cleanup unsafe | **Accept** | The plan relies on control behavior that does not exist and does not reconcile with current force-cleanup behavior. |
| 4. Stage-class identification missing | **Accept** | Implementation cannot reliably know which transitions are factory evidence transitions without a classifier or typed metadata. |
| 5. Blocked schema impossible pre-PR | **Accept, narrowed** | Verification is already conditional for blocked work, but PR URL/head/branch are not; the reviewer finding is valid only for those fields. |
| 6. Locator persistence/read semantics incomplete | **Accept, at medium severity** | Phase 5 names the right types, so this is not a total absence, but durable capture and commit-versus-head semantics are insufficiently precise. |
| 7. Writer validation CLI/boundary owner missing | **Accept, narrowed** | The commit-then-validate sequence itself is coherent, but the command surface and pure/boundary composition are genuinely unspecified. |
| 8. Event-order gaps across control/review/message/crash | **Accept** | The proposed table is useful but incomplete for the actual control plane and crash behavior. |
| 9. Missing negative-path acceptance criteria | **Accept** | The highest-risk bypasses need explicit executable proof, not broad end-to-end prose. |
| 10. Temporary quality blocker classification | **Accept** | Small but real policy ambiguity. |
| Architect claim that post-merge dependence on live PR observation is inherently wrong | **Reject as a high-severity defect** | Fail-closed `unverified` behavior during external unavailability is intentional and safer. The plan may need explicit retry/operator semantics, but merged work should not automatically bypass freshness proof merely because it merged. |
| Minimalist claim that missing pre-merge lineage can never be reconstructed under the no-backfill rule | **Reject** | Requeue/reconstruction can mean rerunning honest work from durable target-repo/issue/CI inputs; it is not transcript backfill. The plan should clarify inputs, but the path is not logically dead. |
| Minimalist claim that pre-yield validation is self-contradictory because the record cannot be validated after commit | **Reject** | The coherent sequence is write, commit, validate committed head, then yield or repair commit. The valid part is captured in finding 7. |
| Minimalist claim that resolver validation of evidence references is artifact-store scope creep | **Reject** | The plan explicitly requires durable references for gate-critical claims while excluding artifact persistence. Resolving references is within scope; storing artifacts would not be. |
| Minimalist claim that final audit/integration machinery is unnecessary bloat | **Reject** | A final adversarial review and ordered end-to-end proof are appropriate for infrastructure whose purpose is preventing false completion. |

## Required revision focus

The next revision should not broaden scope. It should resolve the canonical completion architecture first, then wire migration/control ownership, stage classification, conditional blocked schema fields, and locator capture semantics. After those structural decisions are explicit, tighten the event-order and acceptance matrices. Only then should the plan be considered implementation-ready.
