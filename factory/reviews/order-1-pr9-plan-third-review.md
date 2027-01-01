# Adversarial review: order-1 PR #9 third revised factory-delivery-evidence plan

- Review date: 2027-01-01
- Review target: draft PR #9, branch `recovery/order-1-factory-delivery-evidence-plan`, head `018856e90775260c4fdd9e2af780a16f87d4525b` (`018856e`)
- Revision reviewed: fast-forward revision `b12f449..018856e` plus the full documentation-only PR tree at the reviewed head
- Review mode: fresh non-merging adversarial plan review; no implementation performed and no PR state changed
- Primary reviewed files: `brain/plans/01-factory-delivery-evidence/overview.md` and phases 00-15
- Prior artifact checked: `factory/reviews/order-1-pr9-plan-second-review.md` at `e19e93a595114b6617ea541d6780460a4c8d3d21` on `recovery/order-1-pr9-plan-second-review-2027-01-01`
- Runtime evidence checked: `noodle/internal/state/state.go`, `noodle/internal/ingest/*`, `noodle/internal/reducer/*`, `noodle/internal/orderx/*`, `noodle/internal/projection/projection.go`, `noodle/internal/dispatch/dispatch.go`, `noodle/loop/loop.go`, `canonical_checkpoint.go`, `state_orders.go`, `orders.go`, `loop_cycle_pipeline.go`, `model_routing.go`, `cook_completion.go`, `cook_merge.go`, `merge_cycle.go`, `merger.go`, `control*.go`, `pending_review.go`, `reconcile.go`, and `noodle/worktree/commands_merge.go`

## Reviewer execution note

Brain principles were loaded before review, including boundary discipline, foundational thinking, redesign from first principles, prove it works, fix root causes, make operations idempotent, serialize shared-state mutations, subtract before you add, outcome-oriented execution, and cost-aware delegation. The diff is large, so three lenses were used: Skeptic, Architect, and Minimalist.

The skill's hard constraint was to run reviewers through `codex exec` or `claude -p`. Neither CLI is installed in this environment (`where codex` and `where claude` found no executable), so exact skill compliance was impossible. The attempted independent non-SWE reviewer path was `opencode run -m opencode/big-pickle` (`opencode` 1.19.4). The Minimalist run completed and produced a usable final REJECT review. The Skeptic and Architect runs produced extensive investigation transcripts but had not emitted final numbered verdicts when synthesis was cut off; they were not silently treated as completed reviews. Their concrete observations were used only after independent verification against the target tree. This is a methodology deviation and degraded-reviewer-evidence disclosure, not exact skill compliance.

## Intent

Revise the PR #9 factory-delivery-evidence plan into an implementation-ready, documentation-only design. The intended design makes committed factory delivery records the durable source of truth, prevents canonical/backlog completion before evidence validation, preserves honest blocked/rejected negative evidence, supports retry/rework/control/crash recovery, migrates active legacy factory orders before enforcement, and avoids artifact-store scope creep.

The review's intent check is not whether the prose sounds more complete. It is whether the four structural prerequisites from the prior REJECT are now implementable against the actual Noodle runtime: admission/classification ordering, canonical/legacy topology synchronization, immutable stage/attempt identity, and a precise serialized mutation owner with crash-durable event/fact handoff.

## Verdict: REJECT

The third revision is a real improvement, not a mere restatement. It correctly preserves the canonical merge-fact/completion-authorization split and the honest blocked schema, sequences foundations before enforcement, removes the nonexistent event-journal claim, adds immutable identity, bounded resolver retry, approval state, locator minimization, and a migration runtime owner. Those are meaningful corrections.

It is still not implementation-ready. Fresh high-severity defects remain in the revised design itself: denial/retry paths reference locator versions that no capture event can have persisted; migration deadlocks at the exact writer-exit boundary it is supposed to own; a canonical `merged` stage does not block downstream dispatch in the real planner; scheduler amendments have no canonical topology mutation contract once reverse sync is removed; honest canonical projection statuses are incompatible with the live `orders.json` validation/recovery path; and the mutation executor has no durable applied-mutation record sufficient to satisfy its duplicate/crash claims. These are not broadening requests. They are prerequisites for the already-stated evidence gate to run without deadlock, bypass, or state loss.

## Prior-finding closure matrix

| Prior accepted finding | Status at `018856e` | Assessment |
| --- | --- | --- |
| 1. Classification rollout/order-construction inversion | **Partially closed** | Admission-time validation is now correctly placed before promotion/control mutation in principle (`overview.md:154-160`, phase 04), but scheduler amendments and active-order topology replacement still have no canonical mutation contract, and the compact scheduler wire format/projection consumers were not migrated. |
| 2. Canonical/legacy topology and metadata incompatibility | **Partially closed** | Canonical topology authority and a complete regenerated projection are now explicit (`overview.md:133-137`, phase 03), but the implementation path does not reconcile strict `orderx` validation, live `currentOrders` consumption, or active-order amendment semantics. |
| 3. Positional `stage_index` as durable identity while inserting stages | **Partially closed** | Immutable `StageID`/`AttemptID`/topology versions are a correct root fix (`overview.md:125-137`, phase 02), but positional identity remains embedded in dispatch candidates, pending review, reducer payloads, control paths, merge recovery, and amendment logic; several of those surfaces are outside the phase change lists. |
| 4. Missing serialized mutation owner/event journal/admission-time migration | **Partially closed** | The revision correctly stops claiming an internal event stream and defines a mutex-serialized snapshot-first executor plus continuous migration checks. It still lacks durable applied-mutation evidence and a complete caller/ownership migration path. |
| 5. Approved-review schema missing plus unverified retry churn | **Partially closed** | `ApprovalState` and bounded `EvidenceRetryNode` backoff are real improvements (`overview.md:184-195`), but restart/resume ownership, the existing pending-review file/memory stores, and the processless pre-completion state remain undefined. |
| 6. Writer stage-index plumbing missing | **Closed at the writer-contract level** | The validation command and dispatch contract now use `NOODLE_STAGE_ID`/`NOODLE_ATTEMPT_ID` rather than positional writer identity (`overview.md:93-95`, phases 02 and 09). Residual internal positional routing is counted under finding 3 rather than reopening the writer contract itself. |
| 7. Locator/control state breadth lacks copy-safety contract | **Partially closed** | `RecordLocator` versus minimized `LocatorRef` is much better (`overview.md:283-313`, phase 07), but the capture ordering contradiction in finding 1 means the copy-safety contract cannot yet execute on denial/retry paths. |

The accepted canonical merge-fact/completion-authorization split is preserved in prose: `merge_completed` records only a merge fact and moves `merging -> merged`, while only `stage_completion_authorized` performs `merged -> completed` (`overview.md:170-187`, phase 05). The honest blocked schema is also preserved: branch/PR/head remain conditional, sentinels/nulls are invalid, and negative evidence is not fabricated (`overview.md` and phase 06). The rejection below is about runtime implementability, not a request to abandon either accepted design decision.

## Findings

1. **High — Denial, parking, and retry paths carry `LocatorRef` values before any capture event can durably store the referenced locator.**

   The locator design says full locators are persisted only by capture events, while downstream park/retry/control payloads carry only `LocatorRef` (`brain/plans/01-factory-delivery-evidence/phase-07-record-locator.md:11-13`). The happy path captures locator version 1 inside the ingest `stage_completed` payload (`overview.md:307-312`). But the required negative paths deliberately do **not** emit `stage_completed`: blocking `stage_message`, pre-merge validation failure, schema-valid negative outcomes, and pre-merge/non-mergeable resolver unavailability all go directly to `stage_review_parked` or `stage_evidence_retry_scheduled` with a locator reference (`overview.md:374-390`). Phase 05's event list adds completion/retry/migration events but no pre-completion locator-capture event, and the reducer is required to reject references to missing or mismatched versions (`phase-07-record-locator.md:13`).

   Concrete failure: a malformed implementation record is found by the pre-merge gate. The loop tries to park with `locator_version: 1`, but no canonical capture event exists because `stage_completed` was correctly suppressed. Either the reducer rejects the park as structurally invalid, or it stores a dangling reference that later repair/control cannot resolve. The same hole prevents durable `unverified` retry state before merge. This breaks the core negative evidence and copy-safety contract rather than merely being a schema detail.

   - Lens: Architect; independently verified
   - Principle: boundary-discipline; foundational-thinking; serialize-shared-state-mutations
   - Recommendation: add an explicit canonical locator-capture mutation before every gate decision, or make denial/retry/park events atomic capture-plus-transition events with full locator payloads. Do not emit minimized references until the referenced version is durable.

2. **High — Migration deadlocks at writer exit because the design has no canonical writer-exited/pre-completion state.**

   The migration rules say an order stays migration-`pending` while a writer is active/adopted **or the current stage is running/dispatching/merging**, and that completion is non-advanceable until migration completes (`overview.md:340-345`). In the real runtime, a writer process exiting does not by itself change canonical state: the stage remains `running` until the loop emits ingest `stage_completed`. The revised gate forbids emitting `stage_completed` before migration/evidence validation. Therefore the exact sequence is circular: completion cannot run because migration is pending; migration refuses to run because the canonical stage is still `running`; nothing transitions the stage out of `running` because completion is blocked.

   The same missing lifecycle state affects evidence retry. Pre-merge/non-mergeable `unverified` supposedly leaves the stage in its "pre-completion state" with retry metadata (`overview.md:191-195`), but the current canonical model has no processless `writer-exited-awaiting-validation` state. On restart, existing stale-dispatch reconciliation resets `dispatching`/`running` stages to pending and cancels the last running attempt (`noodle/loop/reconcile.go:216-258`). Phase 14 says retry survives restart, but it does not ordering-guard or replace that reset. A retry node can therefore point at an attempt that startup has just cancelled, with no defined resume semantics.

   Concrete failure: a legacy `factory-issue` writer exits after the migration rollout. `handleCompletion` cannot advance because migration is incomplete. The migration reconciler sees canonical `running` and does nothing. No future event occurs because the writer is already gone. The order is permanently stuck before merge, exactly the class of legitimate-work deadlock the migration phase was intended to avoid.

   - Lens: Skeptic + Architect; independently verified
   - Principle: foundational-thinking; serialize-shared-state-mutations; prove-it-works
   - Recommendation: introduce an explicit canonical post-writer-exit/pre-completion lifecycle state or attempt fact, use it in migration/evidence retry ordering, and run retry reconciliation before stale-dispatch reset or exempt durable retry nodes with precise semantics.

3. **High — A canonical `merged` stage does not block downstream dispatch in the actual planner.**

   Promotion currently initializes every empty stage status to `pending` (`noodle/internal/reducer/reducer.go:442-447`). `firstPendingStage` selects the first stage whose status is empty or `pending` (`noodle/internal/dispatch/dispatch.go:285-308`). `OrderBusyIndex` is the mechanism that prevents overlapping dispatch, but `IsBusy` currently includes only `dispatching`, `running`, `merging`, and `review` (`noodle/internal/state/state.go:179-187`, `301-315`). The plan adds canonical `merged` but never assigns an owner for `internal/dispatch/dispatch.go`, `IsBusy`, or order-level retry blocking. The overview only says dispatch is blocked "for that stage" while a retry node exists (`overview.md:191-195`).

   Concrete failure: implementation merges successfully, `merge_completed` is durable, and post-merge GitHub resolution is unavailable. The stage becomes canonical `merged` with retry metadata. Because `merged` is not busy and the quality stage is already `pending`, the next dispatch cycle selects quality before implementation completion authorization exists. Even if quality later fails validation, the factory has already started downstream work out of order and can create confusing negative evidence or consume repair/control slots. This erodes the merge/authorization split in practice even though the reducer prose is correct.

   - Lens: Architect; independently verified
   - Principle: boundary-discipline; prove-it-works; fix-root-causes
   - Recommendation: make `merged` and durable evidence-retry states order-blocking in the canonical dispatch planner, explicitly update `internal/dispatch/dispatch.go`/`IsBusy`, and test that no downstream pending stage dispatches before `stage_completion_authorized`.

4. **High — Scheduler amendment and replacement still have no canonical topology mutation contract once reverse synchronization is removed.**

   `consumeOrdersNext` does not merely admit new orders. It can replace failed orders and amend active orders (`noodle/loop/orders.go:338-357`). `mergeAmendedActiveOrder` preserves the current stage only if it can find a matching definition; otherwise it rebuilds the pipeline from the completed prefix plus incoming stages and can omit the active stage entirely (`orders.go:374-401`). `cancelSupersededActiveCooks` then kills cooks whose current stage no longer matches (`loop_cycle_pipeline.go:86-125`). Current canonical `reduceSchedulePromoted` silently no-ops when the order ID already exists (`noodle/internal/reducer/reducer.go:419-431`); there is no canonical amendment/replacement event. Meanwhile `handlePromotionResult` still writes legacy orders first, reverse-syncs canonical state from them, and only then emits promotion events (`loop_cycle_pipeline.go:63-82`, `state_orders.go:34-47`).

   The revised plan correctly says canonical topology becomes authoritative and reverse sync is removed (`overview.md:133-137`), and it names scheduler amendment as an admission context (`phase-04-admission-classification.md:17-19`). But it never defines the atomic canonical event/legality contract for amending an active order, replacing a failed order, or preserving an in-flight/merging evidence stage. Classification of the incoming file is not enough.

   Concrete failure: the scheduler emits an amendment inserting a recovery/decision stage while implementation is running or merging. If the current stage definition differs because classification/metadata was stamped, the legacy amendment algorithm can drop that stage and cancel the writer. After reverse-sync deletion, the amendment may never reach canonical state at all because `schedule_promoted` no-ops for an existing order. Either outcome can erase or bypass the very evidence lineage the plan is supposed to protect.

   - Lens: Architect + Minimalist; independently verified
   - Principle: boundary-discipline; migrate-callers-then-delete-legacy-apis; foundational-thinking
   - Recommendation: define explicit canonical topology amendment/replacement mutations with expected topology versions, immutable stage IDs, legality rules for active/merging/merged stages, and atomic projection regeneration before removing the legacy reverse-sync bridge.

5. **High — Honest canonical projection statuses are incompatible with the live `orders.json` validation/recovery path.**

   The plan requires the regenerated orders projection to carry canonical statuses honestly rather than collapsing `review`, `merged`, or evidence-retry states (`overview.md:133-135`). The live `orderx` schema permits only `pending`, `active`, `merging`, `completed`, `failed`, and `cancelled` (`noodle/internal/orderx/types.go:14-21`, `98-107`). Every scheduler preparation cycle reads `currentOrders`, validates it, and on validation failure replaces the orders file with a schedule-repair bootstrap (`noodle/loop/loop_cycle_pipeline.go:267-298`, `331-365`). `orderx.NormalizeAndValidateOrders` rejects unknown stage statuses (`noodle/internal/orderx/orders.go:198-215`). The strict scheduler compact wire format also has no explicit `stage_class` field and rejects unknown keys (`noodle/internal/orderx/compact.go:10-20`, `37-50`).

   Concrete failure: the first post-merge evidence retry writes canonical `merged` into the projection. The next loop cycle treats the projection as invalid scheduler state and enters the repair rewrite path, potentially replacing the operational view with a bootstrap repair order on every cycle. Separately, a scheduler that follows the plan and emits explicit class metadata at the wrong wire level is rejected before classification can run. Phase 03 does not own `orderx` schema migration or the runtime consumers that still treat the projection as input.

   - Lens: Architect + Skeptic; independently verified
   - Principle: migrate-callers-then-delete-legacy-apis; boundary-discipline; prove-it-works
   - Recommendation: version and migrate the orders wire/projection schema and every consumer before writing canonical-only statuses/classes, or keep a strictly legacy-compatible external projection while canonical consumers use a separate canonical view. Do not leave `orders.json` simultaneously "never authority" and live scheduler input.

6. **High — The mutation executor lacks a durable applied-mutation record and a complete ownership migration path, so its crash/idempotency acceptance criterion is not yet implementable.**

   The executor sequence correctly avoids a nonexistent general event journal and uses snapshot-first persistence (`overview.md:101-121`). It also requires deterministic mutation IDs and says duplicate mutation IDs do not apply twice (`overview.md:117`, `phase-00-mutation-executor.md:27-29`). But the durable snapshot contains only canonical state, an effect ledger, and generation time (`noodle/internal/reducer/snapshot.go:13-19`). The effect ledger stores only effects keyed by `event-<id>-effect-<n>` (`noodle/internal/reducer/types.go:75-100`), many canonical mutations emit no effects, and duplicate effect IDs are silently ignored (`noodle/internal/reducer/ledger.go:24-43`). The only existing applied-idempotency index is memory-only (`noodle/internal/ingest/index.go:5-34`) and is marked before reduction/persistence (`noodle/internal/ingest/ingester.go:58-72`). Phase 00's data structures do not add a durable mutation-ID registry or a rule proving every mutation is naturally convergent (`phase-00-mutation-executor.md:15-20`).

   The ownership migration is likewise incomplete. The current loop still contains direct canonical mutation/checkpoint paths outside `emitEventChecked`, including stale-dispatch reconciliation, pending-review reconciliation, schedule recovery, completion cleanup, order promotion, and legacy reverse-sync (`noodle/loop/reconcile.go:216-281`, `pending_review.go:150-170`, `schedule_recovery.go:286-311`, `cook_completion.go:336,492-493`, `loop_cycle_pipeline.go:75-82`, `canonical_checkpoint.go:349-365`). Some of these may be migrated in later phases, but the plan does not enumerate the full caller surface or define intermediate invariants. `emitEvent` also currently logs and suppresses `emitEventChecked` errors (`noodle/loop/loop.go:649-686`), conflicting with a crash-contract caller being able to know whether a mutation landed.

   Concrete failure: a control or migration mutation snapshot write succeeds but the ack/projection write crashes before the caller learns success. On restart there is no durable key proving that exact mutation was applied. Retrying can duplicate non-convergent topology/control history or be wrongly deduped based on memory-only state. Conversely, if the snapshot write fails after in-memory reduction but before persistence, the caller cannot safely infer whether a retry will converge because the mutation registry is not part of the durable contract.

   - Lens: Architect + Minimalist; independently verified
   - Principle: make-operations-idempotent; serialize-shared-state-mutations; prove-it-works
   - Recommendation: persist an applied-mutation registry or prove/type-enforce natural convergence for every mutation class, include it in the snapshot schema, migrate or eliminate every direct canonical writer, and make caller-visible success/failure part of the executor contract.

7. **Medium — Approval durability is improved but still split across unresolved stores, and control enforcement is sequenced after normal enforcement begins.**

   The revision adds a versioned `ApprovalState` in canonical snapshot state (`overview.md:184`, phase 13), which is the right direction. The current runtime, however, uses three overlapping representations: canonical `PendingReviews`, `pending-review.json`, and `l.cooks.pendingReview` (`noodle/loop/pending_review.go:17-60`, `107-178`). `controlMerge` reads the in-memory map and emits approval/completion before merge (`noodle/loop/control_review.go:12-75`). Phase 13 does not state whether `pending-review.json` becomes a projection, is deleted, or remains authoritative during migration, nor does it assign the startup resume owner for approved-but-not-yet-completed review.

   Separately, `controlAdvance` still force-kills the active session before validation or canonical mutation (`noodle/loop/control_scheduler.go:21-65`). Phase 13 correctly requires validate-before-kill, but phase 12 enables normal enforcement before phase 13. If phases are landed incrementally as written, control paths remain a bypass during the intermediate rollout; if they are not, the plan should say enforcement is feature-flagged until both normal and control gates are complete.

   Concrete failure: approval is durably written, then the process crashes before merge/completion. Restart reloads or prunes pending review through the old file/memory path with no defined resume owner, so the same approval can be lost, repeated, or blocked indefinitely. During rollout, manual advance can still kill a writer before evidence validation and then emit synthetic non-mergeable completion.

   - Lens: Skeptic + Architect
   - Principle: boundary-discipline; serialize-shared-state-mutations; prove-it-works
   - Recommendation: make canonical pending review the single authority, define the file as derived projection or delete it, assign restart resume ownership for approved reviews, and do not enable any enforcement mode until control-path parity is active.

8. **Medium — Rollout ordering contradicts itself for writer schema rollout versus active-order migration.**

   The overview says phases 06-10 build the contract, locator, policy, validation command, and writer instructions before phase 11 migration (`overview.md:482`). Phase 15 instead says runtime rollout order is foundations, active-order migration second, writer/schema rollout third, enforcement last (`phase-15-rollout-end-to-end.md:9-18`). Active legacy migration itself depends on schema-v1 writer instructions when resetting or inserting evidence-owning repair/retry stages (`overview.md:351-358`). The plan does not resolve which ordering is authoritative.

   Concrete failure: implementers following phase 15 migrate and reset an in-flight legacy writer before writer/schema rollout, producing a new attempt that cannot execute the required schema-v1 contract. Implementers following the overview delay migration until after writer rollout, leaving active legacy orders unclassified longer than the migration-first rollout expects. This is not just documentation noise because phase 15 is supposed to be the executable rollout dependency check.

   - Lens: Minimalist + Architect
   - Principle: outcome-oriented-execution; cost-aware-delegation; prove-it-works
   - Recommendation: choose one rollout dependency order and encode it in `RolloutState` tests. If migration supplies schema-v1 instructions itself, say so explicitly and remove the contradictory writer-third ordering.

## What went well

- The canonical merge-fact/completion-authorization split remains the correct first-principles design and is now sequenced before enforcement rather than being retrofitted into `advanceAndPersist`.
- The honest blocked schema remains strong: no fake branch/PR/head sentinels, explicit negative outcomes, and conditional external provenance.
- The revision correctly abandons the prior nonexistent internal-event-stream claim and chooses a snapshot-first mutation contract instead.
- Immutable stage/attempt identity, topology versioning, admission-time classification, bounded resolver retry, structured merge outcomes before cleanup, and `LocatorRef` minimization are all real conceptual improvements.
- Migration correctly prohibits direct record writes by the reconciler and keeps actual evidence mutation inside evidence-owning repair/retry stages.

## Lead judgment

| Finding/reviewer claim | Decision | Rationale |
| --- | --- | --- |
| 1. `LocatorRef` is referenced before capture | **Accept** | This is an internal ordering contradiction in the revised plan, not merely a missing implementation detail. |
| 2. Migration/evidence retry lack a post-writer-exit canonical state | **Accept** | The running-stage guard and completion gate form a concrete circular wait; retry restart semantics are undefined without the same state. |
| 3. `merged` does not block downstream dispatch | **Accept** | The actual planner data flow demonstrates the bypass, and no phase owns the required planner/status change. |
| 4. Scheduler amendment has no canonical topology mutation contract | **Accept** | Active-order amendment is a real mutation class in current Noodle, not an edge case invented by reviewers. |
| 5. Canonical projection statuses conflict with live `orderx` consumers | **Accept** | Writing honest statuses before schema/consumer migration triggers the existing validation repair path. |
| 6. Mutation idempotency/ownership contract is incomplete | **Accept** | The snapshot/effect ledger does not durable-record applied mutations, and direct canonical writers remain outside the claimed owner. |
| 7. Approval/control migration remains unresolved | **Accept as medium** | Fail-closed behavior is likely, but restart/resume and rollout parity are under-specified. |
| 8. Rollout order contradiction | **Accept as medium** | It is fixable, but phase 15 cannot serve as an executable dependency check while self-contradictory. |
| Reviewer claim that minimized `LocatorRef` alone makes merge workers impossible | **Reject as stated** | Physical merge inputs can still be carried immutably in `MergeRequest`; the locator reference is only canonical correlation. The valid residual is covered by mutation/topology ownership findings, not a fundamental impossibility. |
| Reviewer claim that existing direct/recovery `merge_completed` emitters prove the planned handoff cannot work | **Reject as stated** | The plan explicitly intends to rewrite those paths. The valid concern is incomplete crash/idempotency semantics, not the mere existence of legacy emitters. |
| Reviewer claim that retry timers cannot wake because the loop lacks a tick | **Reject** | The loop has a short recurring cycle; the real defect is lifecycle/dispatch semantics, not absence of a timer. |
| Reviewer claim that migration backfill is impossible whenever durable inputs are absent | **Reject** | The plan already says insufficient durable inputs lead to reconstruction/repair rather than fabricated backfill. The deadlock in finding 2 is real, but missing inputs alone do not prove deadlock. |
| Reviewer claim that post-merge parking inherently violates the merge/authorization split | **Reject** | Parking a merged stage for control is a non-completion transition and can be legal if merge facts/locators are durable; the split prohibits completion without authorization, not all control disposition. |
| Minimalist claim that the locator schema is broader than necessary | **Partially reject** | Some fields are redundant, but exact pre/post heads, source refs, blob digests, and preservation refs are needed for the stated crash and negative-evidence goals. The accepted defect is capture/copy ordering, not the mere width of the schema. |
| Minimalist suggestion to collapse migration into existing control primitives | **Reject as a complete solution** | Active/adopted legacy writers and crash recovery require durable migration state. The implementation should be simplified, but deleting migration state would not preserve audit or concurrency requirements. |

## Required revision focus

Do not broaden the evidence schema or implement backlog item 2. Revise the existing plan around these concrete blockers:

1. Add a canonical capture/denial ordering that makes locator versions exist before any minimized reference is emitted.
2. Define the post-writer-exit/pre-completion canonical lifecycle state and use it consistently in migration, evidence retry, stale-dispatch recovery, and completion.
3. Update the real dispatch model so `merged`/evidence retry blocks downstream work until completion authorization.
4. Define canonical scheduler amendment/replacement topology mutations before reverse sync is deleted.
5. Migrate the orders wire/projection schema and consumers, or keep projection strictly legacy-compatible while canonical consumers use a separate view.
6. Add durable applied-mutation evidence or prove natural convergence for every mutation class, then migrate every direct canonical writer to the executor.
7. Resolve pending-review store ownership, control-gate rollout parity, and the writer-versus-migration rollout order.

The next review should not re-litigate the accepted merge/authorization split or honest blocked schema. It should verify whether these runtime state-machine, topology, projection, and durability holes have been closed without expanding scope.
