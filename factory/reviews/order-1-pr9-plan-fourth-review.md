# Adversarial review: order-1 PR #9 fourth revised factory-delivery-evidence plan

- Review date: 2027-01-01
- Review target: draft PR #9, branch `recovery/order-1-factory-delivery-evidence-plan`, head `823f4735281e3e61a4f1841bc67d4fa4be26036a` (`823f473`)
- Revision reviewed: fast-forward revision `018856e..823f473` plus the full documentation-only PR tree at the reviewed head
- Review mode: fresh non-merging adversarial plan review; no implementation performed and no PR state changed
- Primary reviewed files: `brain/plans/01-factory-delivery-evidence/overview.md` and phases 00-15
- Prior artifact checked: `factory/reviews/order-1-pr9-plan-third-review.md` at `f4c3981283cd4967c415447edc9c2e3a83f132e1` on `recovery/order-1-pr9-plan-third-review-2027-01-01`
- Runtime evidence checked: `noodle/internal/state/state.go`, `noodle/internal/ingest/*`, `noodle/internal/reducer/*`, `noodle/internal/orderx/*`, `noodle/internal/projection/projection.go`, `noodle/internal/dispatch/dispatch.go`, `noodle/loop/canonical_checkpoint.go`, `state_orders.go`, `orders.go`, `loop_cycle_pipeline.go`, `model_routing.go`, `cook_completion.go`, `cook_spawn.go`, `cook_merge.go`, `merge_cycle.go`, `merger.go`, `control*.go`, `pending_review.go`, `reconcile.go`, `schedule.go`, `schedule_recovery.go`, and `noodle/worktree/commands_merge.go`

## Reviewer execution note

Brain principles were loaded before review, including boundary discipline, foundational thinking, redesign from first principles, prove it works, fix root causes, make operations idempotent, serialize shared-state mutations, subtract before you add, outcome-oriented execution, and cost-aware delegation. The diff is large, so three lenses were assigned: Skeptic, Architect, and Minimalist.

The skill's hard constraint was to run reviewers through `codex exec` or `claude -p`. Neither CLI is installed in this environment, so exact skill compliance was impossible. The fallback independent non-SWE reviewer path was `opencode run --pure --auto` (`opencode` 1.19.4) with free non-SWE models. The Minimalist (`opencode/flint-v1.1-free`) completed and emitted a final numbered REJECT review. The Architect (`opencode/deepseek-v4.1-flash-free`) and Skeptic (`opencode/big-pickle`) produced investigation transcripts but no final numbered verdict after roughly twenty minutes; they were cut off and are not treated as completed reviewers. Their concrete candidate observations were used only when independently verified against the target tree. This is a methodology deviation and degraded-reviewer-evidence disclosure, not exact skill compliance.

## Intent

Revise the PR #9 factory-delivery-evidence plan into an implementation-ready, documentation-only design. The intended design makes committed factory delivery records the durable source of truth, prevents canonical/backlog completion before evidence validation, preserves honest blocked/rejected negative evidence, supports retry/rework/control/crash recovery, migrates active legacy factory orders before enforcement, and avoids artifact-store scope creep.

This review does not re-litigate the accepted merge-fact/completion-authorization split or the honest conditional blocked schema. The intent check is whether the third review's seven required runtime state-machine, topology, projection, and durability holes are now closed in a way an implementer can execute against the real Noodle runtime.

## Verdict: REJECT

The fourth revision closes several major conceptual holes from the third review. Capture-before-reference ordering is now explicit, `writer_exited` is a real canonical lifecycle concept, scheduler topology amendment/replacement is defined, the projection choice is correctly narrowed to legacy-compatible wire output, the mutation executor has durable applied-mutation evidence, and the writer-rollout/migration/enforcement order is no longer self-contradictory.

It is still not implementation-ready. Three remaining high-severity defects are concrete state-machine or migration holes rather than missing implementation work: existing canonical snapshots cannot enter the immutable-identity/writer-exited lifecycle in the order the plan specifies; post-merge parked review approval has no valid canonical transition back to completion; and migration can reset a reviewed legacy stage without removing or resolving the canonical pending-review node that blocks redispatch. Additional medium-severity gaps remain in dispatch capacity semantics, dispatch-time routing mutation ownership, scheduler amendment correlation, rollout compatibility, and migration recovery. These are inside the seven required revision-focus items, not scope broadening.

## Prior-finding closure matrix

| Third-review required item | Status at `823f473` | Assessment |
| --- | --- | --- |
| 1. Canonical capture/denial ordering makes locator versions exist before any minimized reference is emitted | **Closed** | `overview.md:190-204,331-348` now requires writer-exit then full locator capture before policy, denial, park, retry, approval, close, or merge reference. Missing records carry no reference. The merge fact is also the full merged-locator capture. The early-control capture rule is not inherently contradictory because it creates an immutable earlier version and post-exit capture creates a new version if needed. |
| 2. Post-writer-exit/pre-completion canonical lifecycle state is defined and used consistently | **Partially closed** | `writer_exited` is well defined and is explicitly shared by completion, migration, evidence retry, stale-dispatch recovery, and control (`overview.md:190-209`). However the startup order requires writer-exit emission before missing immutable identity is repaired, and post-merge parked review lacks a valid approval transition (findings 1-2). |
| 3. Real dispatch model blocks downstream work until completion authorization | **Mostly closed** | The plan names the real planner and requires `writer_exited`, `merged`, review, and evidence-retry-bearing stages to be order-blocking (`overview.md:146,537`; phase 05). That closes the downstream-dispatch hole in principle. The residual problem is that the same `OrderBusyIndex` is also global capacity accounting, so non-running retry states starve unrelated orders (finding 4). |
| 4. Canonical scheduler amendment/replacement topology mutations are defined before reverse sync is deleted | **Mostly closed** | `order_topology_amended` and `order_topology_replaced` are now explicit, identity-bearing, expected-version mutations with busy/terminal immutability (`overview.md:148-155`; phase 03). The remaining gap is the external scheduler round-trip/correlation contract and the pre-existing identity upgrade path (findings 1 and 6). |
| 5. Orders wire/projection schema and consumers migrated, or projection kept strictly legacy-compatible | **Closed in design** | The revision chooses the correct second option: external projection remains legacy-enum-compatible, canonical detail moves to additive `extra`, and canonical consumers read canonical state (`overview.md:140-146`; phase 03). The existing compact format already has `extra` (`noodle/internal/orderx/compact.go:10-19`), so no unsupported top-level key is needed. The minor existing `skipped -> cancelled` collapse should be documented but is not a blocker because canonical status is additive metadata. |
| 6. Durable applied-mutation evidence and complete writer migration to the executor | **Partially closed** | The applied-mutation registry and snapshot-first executor sequence are a real root fix (`overview.md:103-126`; phase 00). But at least dispatch-time routing assignment is a live mutation class without a canonical replacement, and existing canonical snapshots have no identity/schema upgrade mutation (findings 1 and 5). |
| 7. Pending-review ownership, control-gate rollout parity, and writer-versus-migration rollout order | **Partially open** | Canonical pending review as authority, durable approval state, a single resume owner, one shared disabled enforcement flag, and writer-instructions-before-migration are all improvements (`overview.md:208,522-524`; phases 13-15). They are undercut by the post-merge approval transition contradiction, migration/pending-review reset deadlock, and unspecified flag-off authorization compatibility (findings 2, 3, and 7). |

## Findings

1. **High — Existing canonical snapshots cannot enter the new immutable-identity/writer-exited lifecycle in the order specified.**

   The real canonical snapshot is loaded when present (`noodle/loop/canonical_checkpoint.go:27-62`); it is not re-bootstrapped. Current `StageNode` has no `StageID`, `PendingReviewNode` is positional, and attempt IDs are positional strings such as `order-index-attempt-n` (`noodle/internal/state/state.go:105-157`, `noodle/loop/cook_spawn.go:424-426`). The fourth plan makes immutable stage/attempt identity authoritative (`overview.md:132-146`) and requires `stage_writer_exited` for a processless post-exit attempt (`overview.md:190-202`). But startup ordering says writer-liveness reconciliation emits `stage_writer_exited` first, and only afterwards scans for missing immutable identity (`overview.md:365`). Migration later says it can assign missing identity, but a live or just-exited legacy writer cannot reach that point because the writer-exit event itself requires the missing immutable identity. Existing positional attempt IDs have the same problem.

   Concrete failure: an installation already has `state.snapshot.json` with an active legacy factory stage written by the current runtime. After upgrade the writer process is gone. Recovery must emit `stage_writer_exited`, but there is no canonical `stage_id` and no immutable `attempt_id` to put in the event. The scan that could mint identity has not run yet, migration remains pending while the stage is `running`, and stale-dispatch reset is forbidden for a post-exit writer. The order wedges at exactly the boundary the revision claims to fix.

   - Lens: Skeptic + Architect; independently verified
   - Principle: migrate-callers-then-delete-legacy-apis; foundational-thinking; prove-it-works
   - Recommendation: add an explicit canonical snapshot schema/identity upgrade before writer-liveness reconciliation. It must mint stable stage/attempt IDs for every existing canonical order, pending review, merge-recovery node, locator-less legacy attempt, and replacement history placeholder through one executor-owned import/upgrade mutation. Only then run writer-exit, migration, dispatch, or merge recovery.

2. **High — Post-merge parked review approval has no valid canonical transition back to completion.**

   Post-merge denial or control parking emits `stage_review_parked` with the merged locator and leaves the stage in canonical `review` (`overview.md:410-411,444`). The generic approved pending-review sequence then says `stage_review_approved -> stage_completed -> merge/non-merge sequence` (`overview.md:417`). But `stage_completed` is defined as moving `writer_exited -> merging`, or `review -> merging` only when review was the pre-merge gate disposition (`overview.md:192`). A post-merge parked stage already has a durable merge fact; sending it back to `merging` either duplicates/restarts a merge that already landed or strands because no second `merge_completed` will ever arrive. The adjacent text correctly says pending-review approval uses the shared post-merge authorization path (`overview.md:205-206`), but does not reconcile that with the mandatory `stage_completed` sequence or the reducer transition.

   Concrete failure: a merged implementation stage is parked because post-merge validation denied or required control. A human approves after the problem is fixed. Following the event table emits `stage_completed`; the reducer moves `review -> merging` even though the merge fact already exists. The physical merge is not rerun or is rerun incorrectly, and `stage_completion_authorized` remains impossible because the stage is not canonical `merged` in the intended sense. Following the shared authorization text instead skips `stage_completed`, violating the ordered approval sequence and leaving the implementer to invent the transition.

   - Lens: Skeptic; independently verified
   - Principle: boundary-discipline; fix-root-causes; prove-it-works
   - Recommendation: split pre-merge and post-merge parked review explicitly. For a park carrying a landed merge fact, approval should transition directly through the shared merged-stage authorization path to `stage_completion_authorized` after fresh validation, without re-entering `merging` or re-emitting `stage_completed`. Encode that in reducer transition tables, crash matrix rows, and tests.

3. **High — Migration reset of a reviewed legacy stage can deadlock on the canonical pending-review node.**

   Legacy active orders at `quality` or `reflect` can already be parked in review. Migration treats those processless stages as in-flight legacy attempts and resets them as migration-cancelled before redispatch (`overview.md:380-381`). The migration transition is specified as classifying stages, upgrading instructions, cancelling/resetting attempts, and inserting repair/retry stages (`overview.md:370`), but it never says that the canonical `PendingReviews` node is removed, terminalized, retargeted, or otherwise reconciled. Only close-incomplete explicitly removes pending review (`overview.md:295`). In the real dispatcher the pending-review map is an external blocker before candidate selection (`noodle/loop/model_routing.go:27-33`), so leaving the node blocks the reset stage from dispatching. Existing `dispatch_requested` deletes the node only after dispatch is already requested, which cannot happen while the node itself blocks dispatch.

   Concrete failure: a legacy order is parked in quality review during upgrade. Migration correctly resets the quality stage to pending with schema-v1 instructions, but the canonical pending-review node remains. The next cycle marks the order `pending_review`; no dispatch is requested; therefore no reducer path removes the stale review node. If instead the node is left resumable, it points at the old positional/terminalized attempt and violates the new immutable-attempt ownership rule.

   - Lens: Skeptic + Architect; independently verified
   - Principle: serialize-shared-state-mutations; boundary-discipline; make-operations-idempotent
   - Recommendation: make the migration reducer event explicitly atomic with pending-review disposition: remove or terminalize the stale pending-review node when resetting the stage, preserve its locator/negative evidence, and define how any durable approval state is invalidated. Add a restart test for legacy quality/reflect review parks.

4. **Medium — `writer_exited`, `merged`, and evidence-retry states block unrelated orders by consuming global worker capacity.**

   The plan correctly requires these states to block downstream stages in the same order, but it implements that requirement by making them busy in `IsBusy`/`OrderBusyIndex` (`overview.md:146`; phase 05). In the real planner `len(OrderBusyIndex())` is subtracted from global capacity (`noodle/internal/dispatch/dispatch.go:43-45`) and again in loop spawn filtering (`noodle/loop/model_routing.go:35-37,117-120`). A `writer_exited` or `merged` stage has no live writer process, and an evidence-retry node may wait through the bounded backoff schedule. Those states should serialize the order, not consume a worker slot for unrelated orders.

   Concrete failure: with max concurrency one, a post-merge resolver outage parks a stage in `merged` with retry metadata for many minutes. No writer is running, but `busyCount` remains one, so `available` is zero and every unrelated order is capacity-blocked until resolver recovery or exhaustion. This is a scheduling outage created by the gate, not a required evidence-safety invariant.

   - Lens: Architect; independently verified
   - Principle: outcome-oriented-execution; boundary-discipline; subtract-before-you-add
   - Recommendation: separate per-order blockage from execution capacity. Keep writer/merge/retry states order-blocking in candidate selection, but count only live/adopted writer processes or genuinely executing dispatching/running stages toward global concurrency.

5. **Medium — Dispatch-time routing assignment is a live canonical mutation class with no executor-owned replacement.**

   `planCycleSpawns` resolves provider, model, inherited-model state, and Devin model role at dispatch time (`noodle/loop/model_routing.go:53-115`). `spawnCook` persists that assignment through `ensureOrderStageModelAssignment` (`noodle/loop/cook_spawn.go:43-65`), which mutates `orders.json` (`noodle/loop/state_orders.go:148-187`) and currently reaches canonical state only through the reverse-sync path the plan deletes. The existing `dispatch_requested` reducer payload carries order/stage/attempt/session/worktree fields, not the resolved provider/model/role assignment (`noodle/internal/reducer/reducer.go:55-65,112-142`). Phase 02 says `model_routing.go` and `cook_spawn.go` move to immutable identity, and phase 03 deletes reverse sync, but no phase defines the canonical mutation/event payload that durably records the routing assignment before dispatch.

   Concrete failure: after reverse sync is removed, a first dispatch can start with a resolved role/model that never enters canonical state. Restart/adoption then cannot reconstruct the role reservation accurately, two writers can collide on a Devin role, or the projection disagrees with the actual dispatched model. The static executor-ownership test will catch the old write, but the plan gives no replacement design.

   - Lens: Architect + Minimalist; independently verified
   - Principle: migrate-callers-then-delete-legacy-apis; serialize-shared-state-mutations; boundary-discipline
   - Recommendation: enumerate dispatch-time routing assignment in the writer inventory and define its executor-owned canonical mutation, probably as part of `dispatch_requested` with resolved provider/model/role/inheritance metadata validated by the reducer.

6. **Medium — Scheduler amendment correlation requires `noodle_stage_id` round-trip, but the scheduler wire contract does not establish that obligation.**

   `order_topology_amended` requires every retained existing stage to correlate by `noodle_stage_id` in `extra` (`overview.md:150`). The compact scheduler format permits `extra` but does not require it (`noodle/internal/orderx/compact.go:10-19`), and the scheduler prompt/schema surface in `noodle/loop/schedule.go:231-287` has no rule that projected correlation keys are opaque required round-trip data. None of the phase change lists owns the scheduler skill/prompt/schema documentation needed to make the model preserve those keys. Existing compact parsing preserves nested `extra`, but omission is legal.

   Concrete failure: the loop projects an active order with `extra.noodle_stage_id`. The scheduler legitimately emits an amended compact order while omitting `extra` because the wire schema marks it optional. Admission cannot correlate retained pending stages, rejects the amendment as invalid scheduler output, and scheduler repair repeats the same failure. Active-order amendment is effectively unavailable even though the canonical mutation itself is well formed.

   - Lens: Architect; independently verified
   - Principle: migrate-callers-then-delete-legacy-apis; boundary-discipline; prove-it-works
   - Recommendation: make `noodle_stage_id`, `noodle_attempt_id` when present, topology version, and class metadata explicit required round-trip correlation fields for retained stages in the scheduler input/output contract. Assign the scheduler skill/schema-prompt update to the topology phase and test amendment round-trips.

7. **Medium — Rollout compatibility for flag-off factory orders is not a concrete state machine, and the rollout flag itself has no owner.**

   Phase 05 makes `stage_completion_authorized` the only `merged -> completed` path as a structural fact. The rollout text says structural merge facts are active immediately and, with enforcement off, "legacy advancement behavior remains authoritative" (`overview.md:522-524`). But the only explicit auto-authorization rule is for non-factory orders (`overview.md:209-211`). No section says who emits `stage_completion_authorized` for a factory order while the flag is off, at what point legacy behavior authorizes it, or how diagnostics are recorded without changing behavior. The flag's storage/config surface and production enablement guard are also only named abstractly in phases 12-15.

   Concrete failure: phases land incrementally as instructed. A factory stage merges while enforcement is off. `merge_completed` correctly leaves it canonical `merged`; validation records diagnostics but cannot deny; no implementer-visible compatibility path says whether the loop should immediately authorize, wait for control, or preserve the old `advanceAndPersist` behavior. The stage either strands or implementers recreate a second completion path outside the canonical split.

   - Lens: Skeptic + Architect; independently verified
   - Principle: prove-it-works; outcome-oriented-execution; boundary-discipline
   - Recommendation: define the flag object, owner, default, production guard, and exact flag-off compatibility transition. If legacy behavior means auto-authorization, say that factory and non-factory merged stages both receive `stage_completion_authorized` after the merge fact while enforcement is off, with diagnostics attached but non-blocking.

8. **Low — Factory-order classification is ambiguous for leading recovery/scheduler-decision stages.**

   A factory delivery order is defined as an order whose initial stage is implementation (`overview.md:159`), while milestone rules allow recovery/scheduler-decision stages before or after repeated implementation or quality stages (`overview.md:239`). Admission says factory-shaped unclassified orders are rejected, but does not define whether a pipeline with a leading decision/recovery stage followed by `factory-issue` is factory-shaped, invalid, or ordinary non-factory. That leaves a classification edge an implementer can plausibly interpret as a gate bypass.

   - Lens: Architect
   - Principle: boundary-discipline; foundational-thinking
   - Recommendation: define order-level factory-shaped detection precisely. Either prohibit leading non-evidence stages before the first implementation stage at admission or classify the order as factory whenever it contains implementation-classified evidence work and fail closed when the leading topology is unsupported.

9. **Low — Failed migration has no explicit retry/recovery disposition.**

   Migration failure becomes durable `failed`, blocks dispatch, and exposes a control-visible reason (`overview.md:371`). No control transition returns it to `pending` after the operator fixes missing durable inputs or transient preservation/ref problems. Close-incomplete can abandon the order, and replacement may eventually be possible, but neither is a recovery path for a migration that should simply be retried.

   - Lens: Minimalist + Skeptic
   - Principle: make-operations-idempotent; outcome-oriented-execution
   - Recommendation: add an explicit operator/control `retry-migration` or repair disposition that revalidates inputs and reuses the deterministic migration plan ID where appropriate, or state that failed migration is intentionally terminal except for close/replacement.

## What went well

- Capture-before-reference is now a real canonical ordering rule rather than prose, and the merged locator capture is correctly folded into the atomic merge fact.
- The executor design now includes durable applied-mutation evidence in the same snapshot as the transition, avoiding the prior unproven natural-convergence claim.
- Scheduler topology amendment/replacement is much stronger: expected topology versions, pre-minted IDs, busy/terminal immutability, and replacement history are the right shape.
- The projection decision is simpler and safer than the third revision: legacy enum compatibility plus additive `extra` metadata avoids breaking strict `orderx` consumers.
- Canonical pending-review ownership, durable approval state, machine-owned resolver retry, negative-evidence preservation, and the corrected writer-schema-before-migration rollout order are meaningful improvements.

## Lead judgment

| Finding/reviewer claim | Decision | Rationale |
| --- | --- | --- |
| 1. Existing snapshots cannot enter identity/writer-exit lifecycle | **Accept** | The startup ordering contradiction is concrete and affects real current-runtime snapshots. |
| 2. Post-merge parked approval transition is contradictory | **Accept** | The plan gives two incompatible resume paths for the same state. |
| 3. Migration reset leaves pending-review deadlock undefined | **Accept** | Pending review is both a dispatch blocker and part of the state being reset; atomic disposition must be explicit. |
| 4. Busy states consume global capacity | **Accept as medium** | Correctness is preserved, but unrelated-order starvation is an unnecessary scheduling regression. |
| 5. Routing assignment mutation is missing | **Accept as medium** | This is a real live mutation class exposed by deleting reverse sync. |
| 6. Scheduler correlation round-trip is unspecified | **Accept as medium** | Canonical amendment is internally sound but the external wire consumer cannot be relied on to satisfy it. |
| 7. Flag-off rollout compatibility is unspecified | **Accept as medium** | The structural split needs an exact compatibility authorization path before enforcement. |
| 8. Leading decision/recovery classification ambiguity | **Accept as low** | The text probably intends fail-closed behavior but does not define the order-level boundary. |
| 9. Failed migration has no retry path | **Accept as low** | Fail-closed is safe, but operability requires an explicit terminal-vs-retryable decision. |
| Minimalist claim that absence of `writer_exited`, locator types, executor types, and new reducer handlers in the current tree proves nonclosure | **Reject as stated** | This is a plan review; the plan intentionally adds those types. The valid question is whether migration/ownership design is complete, addressed in findings 1 and 5. |
| Minimalist claim that current stale-dispatch reset and live reverse sync prove the plan does not close items 2/4 | **Reject as stated** | Phases 03/14 explicitly assign those paths for removal/migration. The valid residual defects are upgrade ordering and missing mutation classes, not the mere existence of legacy behavior. |
| Minimalist claim that `AdvanceOrder`/`RouteCompletion` violate the merge/authorization split | **Reject as a production defect** | Those helpers are test-only in the reviewed runtime and the plan already says `advanceAndPersist` is not a validation gate. They should be deleted or rewritten, but they are not evidence of a live bypass. |
| Minimalist claim that overview line 335 contradicts writer-exit-before-capture | **Reject** | Early capture for control is explicitly an additional immutable version; post-exit capture still precedes gate decisions. |
| Minimalist claim that current projection has no mapping for new statuses | **Reject as stated** | The plan intentionally changes projection code and chooses the legacy-compatible mapping. The design-level requirement is now clear. |
| Architect candidate that capture-before-kill control advancement is inherently stale | **Reject as a high-severity defect** | The locator pins immutable validated commits and preservation refs retain them. There is residual rollout/control ambiguity, but not proof that capture ordering itself is invalid. |
| Architect/Skeptic transcripts as a whole | **Not counted as completed reviews** | Neither emitted a final numbered verdict before cutoff; only independently verified observations were used. |

## Required revision focus

Do not broaden the evidence schema or implement backlog item 2. Revise the existing plan around these concrete blockers:

1. Add an executor-owned canonical snapshot identity/schema upgrade before writer-liveness reconciliation, covering existing stage, attempt, pending-review, and merge-recovery identities.
2. Split pre-merge and post-merge parked-review resume transitions; post-merge approval must use the merged-stage authorization path without re-entering `merging`.
3. Make migration/pending-review disposition atomic and explicit when migration cancels or resets a reviewed legacy attempt.
4. Separate per-order dispatch blockage from global execution capacity for `writer_exited`, `merged`, and evidence retry.
5. Define the executor-owned canonical mutation for dispatch-time provider/model/role assignment before reverse sync is removed.
6. Make scheduler topology-correlation metadata a required round-trip wire contract and assign the scheduler prompt/skill migration.
7. Specify the rollout flag owner/default/guard and exact flag-off compatibility authorization path for factory merged stages.
8. Decide whether failed migration is terminal or retryable, and encode the chosen control path.

The next review should again avoid re-litigating the accepted merge/authorization split and honest blocked schema. It should verify these lifecycle-upgrade, pending-review, mutation-inventory, and rollout-compatibility holes against the real runtime.
