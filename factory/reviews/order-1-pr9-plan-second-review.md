# Adversarial review: order-1 PR #9 second revised factory-delivery-evidence plan

- Review date: 2027-01-01
- Review target: draft PR #9, branch `recovery/order-1-factory-delivery-evidence-plan`, head `b12f44965b5d7f04fce8a277c7c6c8e019467a7c` (`b12f449`)
- Revision reviewed: `5399904..b12f449` plus the full documentation-only PR diff at the reviewed head
- Review mode: fresh non-merging adversarial plan review; no implementation performed
- Primary reviewed files: `brain/plans/01-factory-delivery-evidence/overview.md` and phases 00-11
- Prior artifact checked: `factory/reviews/order-1-pr9-plan-revision-review.md` on `recovery/order-1-pr9-plan-revision-review-artifact`
- Runtime evidence checked: `noodle/internal/ingest/types.go`, `noodle/internal/state/state.go`, `noodle/internal/reducer/reducer.go`, `noodle/internal/orderx/*`, `noodle/loop/canonical_checkpoint.go`, `noodle/loop/state_orders.go`, `noodle/loop/pending_review.go`, `noodle/loop/model_routing.go`, `noodle/loop/orders.go`, `noodle/loop/control*.go`, `noodle/loop/cook_completion.go`, `noodle/loop/cook_merge.go`, `noodle/loop/merge_cycle.go`, `noodle/worktree/commands_merge.go`, and `noodle/worktree/commands_cleanup.go`

## Reviewer execution note

Brain principles were loaded before review, including boundary discipline, foundational thinking, redesign from first principles, prove it works, fix root causes, serialize shared-state mutations, subtract before you add, outcome-oriented execution, and cost-aware delegation. The diff is large, so three lenses were used: Skeptic, Architect, and Minimalist.

The skill's hard constraint was to run reviewers through `codex exec` or `claude -p`. Neither CLI is available in this environment (`where codex` and `where claude` found no executable), so exact skill compliance was impossible. The three completed reviewer outputs instead came from `opencode run -m opencode/big-pickle`, an independent non-SWE reviewer path. This is a methodology deviation and is disclosed rather than silently treated as compliant. Initial open-ended opencode explorations overran their context and were terminated; the final self-contained Skeptic, Architect, and Minimalist runs all completed with status 0 and produced usable findings. Those outputs were deduplicated and independently checked against the code before synthesis.

## Intent

Revise the PR #9 factory-delivery-evidence plan into an implementation-ready, documentation-only design. The intended design makes committed factory delivery records the durable source of truth, prevents canonical/backlog completion before evidence validation, preserves honest blocked/rejected negative evidence, supports retry/rework/control/crash recovery, migrates active legacy factory orders before enforcement, and avoids artifact-store scope creep.

## Verdict: REJECT

The revision correctly fixes the conceptual merge-versus-completion architecture and closes several prior schema/event-ordering gaps, but it is still not implementation-ready. High-severity reviewer consensus remains on fresh structural defects: stage classification is enforced before the real construction paths can write it, repair/migration topology is incompatible with the canonical/legacy dual-write system, positional `stage_index` is used as durable identity while the plan renumbers stages, and migration/crash serialization rests on a mutation owner and event stream that do not exist.

## Prior-finding closure matrix

| Prior accepted finding | Status at `b12f449` | Assessment |
| --- | --- | --- |
| 1. Post-merge revalidation conflicted with canonical reducer completion | **Mostly closed** | The `merge_completed` fact versus `stage_completion_authorized` split is the right root fix (`overview.md:122-153`, phase 00). Remaining risk is integration/serialization, not the core reducer design. |
| 2. Migration lacked runtime owner/serialization | **Partially closed** | A loop migration reconciler and canonical migration node are now named, but the claimed serialized mutation path/event stream is not real and the dual-write projection cannot carry the planned topology. |
| 3. Close-incomplete/control exits undefined and cleanup unsafe | **Mostly closed conceptually** | Actor/reason, abort, close-incomplete, preservation refs, denial-before-side-effect, and cleanup ordering are now explicit (`overview.md:180-230`, phase 09). Residual defects are positional refs/identity and dual-write persistence rather than absence of a control design. |
| 4. Factory stage classification missing | **Partially closed** | A useful class table now exists, but construction ownership and rollout ordering are wrong; enforcement can begin before real order-admission paths write classes. |
| 5. Blocked schema impossible pre-PR | **Closed** | Branch/PR/head are conditional for delivered work and honestly absent for pre-PR blocked work; sentinels/nulls are invalid (`overview.md:47-60`). |
| 6. Locator persistence/read semantics incomplete | **Mostly closed conceptually** | Capture timing, branch-head versus merged-commit reads, rebase behavior, blob digests, ambiguity, and containment are much more precise (`overview.md:232-270`). However canonical-only locator storage is still vulnerable to the existing legacy sync/projection design. |
| 7. Writer validation CLI/boundary owner missing | **Mostly closed** | Pure schema, locator/git, resolver, and CLI composition are now separate (`overview.md:82-99`, phase 05). The remaining gap is that dispatch does not actually supply the required stage index. |
| 8. Event-order gaps across control/review/message/crash | **Mostly closed** | The revised matrices cover blocking messages, approval, rejection, control advancement, merge facts, denial, repair, abort, close-incomplete, and crash points (`overview.md:313-362`). |
| 9. Missing negative-path acceptance criteria | **Closed** | The acceptance list now explicitly includes denied approval/advancement, resolver outage, ambiguous locators, close-incomplete refs, migration/writer concurrency, and crash ordering (`overview.md:406-430`). |
| 10. Temporary quality blocker classification ambiguous | **Closed** | Quality blocker classes now distinguish temporary external/verification unavailability from missing implementation evidence (`overview.md:63-80`, `163-176`). |

## Findings

1. **High — Stage classification is enforced before the real construction paths can write it, and the rollout order inverts the dependency.**

   The plan requires every new factory stage to carry explicit `factory_stage_class` metadata and says the scheduler owns writing it (`overview.md:103-120`). Yet the only construction change is deferred to phase 11, which depends on all enforcement phases (`phase-11-rollout-and-end-to-end-proof.md:11`; phase ordering at `overview.md:391-404`). Worse, phase 11 names `noodle/internal/scheduler`, but no such package exists. Real construction enters through the LLM-written `.noodle/orders-next.json` promoted by `consumeOrdersNext` (`noodle/loop/orders.go:306-363`) or through `controlEnqueue` (`noodle/loop/control_orders.go:32-79`). Neither path is given a deterministic admission-time class validation/stamping requirement before enforcement.

   The failure is not merely deadlock. The plan defines a factory delivery order as one whose initial stage is implementation-classified and says ordinary non-factory orders remain ungated (`overview.md:103`, `118`). If a post-migration factory order lacks metadata, one reading treats it as missing-class/fail-closed and deadlocks; another treats it as not implementation-classified and therefore out of scope, bypassing the evidence gate entirely. Because `implementation`, `implementation_repair`, and `implementation_rework` all have the same task/skill shape, even correct shape validation cannot independently verify the audit subclass; the deterministic classifier depends on unreliable construction-time metadata that is not yet enforced.

   - Lens: Skeptic + Architect + Minimalist
   - Principle: foundational-thinking; boundary-discipline; prove-it-works
   - Recommendation: move classification to the front of the rollout. Before any gate phase, implement deterministic validation/stamping at the actual admission boundaries (`consumeOrdersNext`, control enqueue/add-stage/repair insertion, and schedule output validation). Define one unambiguous fail-closed state for “factory-shaped but unclassified” orders that blocks evidence advancement without making the order out of scope. Remove the nonexistent `noodle/internal/scheduler` reference.

2. **High — Migration/repair topology cannot survive the current canonical/legacy dual-write design.**

   The repair design depends on one canonical `stage_repair_planned` event atomically terminalizing/resetting/inserting stages and then mirroring the pipeline to legacy orders (`overview.md:202-208`). Migration makes the same claim for `factory_delivery_migration_updated` (`overview.md:278-290`). Current synchronization cannot implement that contract. `syncCanonicalOrderFromLegacyAt` rebuilds every canonical stage from the legacy array and preserves only attempts/merge data from the same positional index (`noodle/loop/canonical_checkpoint.go:318-345`); future canonical-only locators, migration nodes, approved-review metadata, and evidence fields are dropped. `writeOrdersState` invokes that reverse sync whenever legacy orders are written (`noodle/loop/state_orders.go:34-47`). In the other direction, `mirrorLegacyOrderFromCanonical` copies only statuses for the minimum common stage count and never inserts or deletes stages (`noodle/loop/pending_review.go:261-303`). Dispatch then resolves canonical candidates by positional index against the legacy array (`noodle/loop/model_routing.go:53-61`).

   Concrete failure: migration inserts an implementation repair stage before quality. Canonical now has a different topology, but the legacy mirror cannot represent the insertion. Dispatch either cannot find the intended stage or reads the wrong legacy stage at that index. A later unrelated legacy write reconstructs canonical state from the stale legacy array and erases the inserted stage plus locator/migration metadata. This is a root architectural contradiction, not a missing test.

   - Lens: Skeptic + Architect
   - Principle: serialize-shared-state-mutations; redesign-from-first-principles; fix-root-causes
   - Recommendation: redesign the synchronization contract before relying on migration/repair insertion. Either make canonical topology authoritative and regenerate a complete legacy projection from it, or implement exact insert/delete/reindex and metadata preservation in both directions. The plan must name `canonical_checkpoint.go`, `state_orders.go`, `pending_review.go`, and dispatch index resolution as required owners, and prove that unrelated legacy writes cannot erase canonical-only gate state.

3. **High — The plan mutates stage positions while using positional `stage_index` as durable identity.**

   Repair insertion is explicitly positional (`overview.md:190-192`, `202-208`), but locator identity always includes `stage_index` (`overview.md:236-248`) and preservation refs encode it in their names (`overview.md:222`). The same index is embedded in control commands, event payloads, dispatch/cook handles, `PendingReviewNode`, and merge recovery state (`noodle/internal/state/state.go:134-157`). The plan defines no immutable stage ID, attempt-scoped evidence ID, or transactional reindexing rule.

   Concrete failure: quality at index 1 is rejected and parked with a locator/ref. A repair event inserts implementation rework at index 1 and quality retry at index 2, shifting the original quality stage and reflect. The old pending-review node and preservation ref still say index 1, which now denotes the rework stage. A later approval, close-incomplete, retry, or cleanup can validate/preserve/clean the wrong lineage. Even if all rows are updated atomically, the already-created Git ref name cannot be reindexed without losing stable audit identity.

   - Lens: Skeptic + Architect + Minimalist
   - Principle: foundational-thinking; boundary-discipline; serialize-shared-state-mutations
   - Recommendation: introduce immutable `stage_id` and, where needed, `attempt_id` into canonical nodes, control payloads, locators, preservation refs, merge recovery, pending review, and dispatch handles. Treat numeric index as ordering/display only. If positional insertion remains, define explicit migration/reindex semantics for existing refs; preferably do not encode mutable positions in ref names.

4. **High — Migration serialization and crash recovery rely on a mutation owner and event stream that do not exist.**

   The plan states that the loop migration reconciler writes inside “the serialized orders/canonical mutation path used by control operations” and treats that path as the locking primitive (`overview.md:274-280`). It also says a crash in `applying` is safe because “the event stream shows whether the final transition landed” (`overview.md:280`). In current code there is no such named serialized mutation path or lock. `emitEventChecked` applies events in memory and writes only a canonical snapshot; it does not append internal events to a durable journal and is not mutex-protected (`noodle/loop/loop.go:658-688`). Legacy mutations can reconstruct canonical state outside an event transition (`noodle/loop/state_orders.go:34-47`). Merge work explicitly runs on a background goroutine that cannot emit canonical events (`noodle/loop/cook_merge.go:40-43`).

   The plan also scans for legacy migration only during startup (`overview.md:284-290`), while new factory orders can be admitted later through orders-next promotion or control enqueue. A post-startup unclassified order can therefore miss the migration scan entirely. Meanwhile, the merge fact handoff from worker to serialized main-loop mutation owner is not specified: structured merge metadata must cross the queue/result boundary before the main loop can emit `merge_completed` and authorize completion.

   - Lens: Skeptic + Architect
   - Principle: serialize-shared-state-mutations; make-operations-idempotent; boundary-discipline
   - Recommendation: define and implement one concrete single-writer mutation executor for canonical events plus orders projection, guard event application/checkpointing behind it, and make merge workers return structured facts to that owner. Either add a real durable event journal or revise crash claims to use versioned snapshot/migration-node recovery. Run migration/classification at every order-admission and topology-mutation boundary, not only startup.

5. **Medium — Approved pending-review recovery is under-specified, and resolver-unverified retry can hot-loop through a fake approval path.**

   The plan says a crash after ingest `stage_review_approved` leaves “approved pending-review metadata/locator” durable (`overview.md:356`), and phase 09 says approval retains the pending-review node in an approved state. Current `PendingReviewNode` has no approved field or approval metadata (`noodle/internal/state/state.go:142-157`), and neither phase 00 nor phase 09 defines that schema. Since internal canonical events are not journaled, the snapshot node itself must carry this state; otherwise restart cannot distinguish never-approved from approved-but-not-yet-completed.

   Separately, pre-merge/non-mergeable `unverified` is converted into `stage_review_parked` and reconciliation automatically revalidates it, later emitting `stage_review_approved` with synthetic actor `factory-delivery-gate` (`overview.md:151`). No bounded backoff or retry budget is specified. With the loop's normal short cycle, a GitHub/network outage can produce continuous resolver calls and review-state churn while also blurring the meaning of human/control approval.

   - Lens: Architect + Minimalist
   - Principle: prove-it-works; outcome-oriented-execution; cost-aware-delegation
   - Recommendation: add an explicit versioned pending-review approval state/schema if approval is meant to survive restart. Model resolver-unverified as a retryable gate block with bounded backoff and last diagnostic rather than as human-style parked review plus synthetic approval.

6. **Medium — The writer CLI requires an exact stage index that dispatch never supplies.**

   The writer command is `noodle factory-delivery validate <order-id> --stage-index <n>`, and the plan asserts that dispatch supplies the exact stage index because repeated task keys are ambiguous (`overview.md:95`). Current `buildCookPrompt` includes order ID, plan, task, skill, prompt, rationale, extra prompt, and resume context but no stage index (`noodle/loop/util.go:14-41`); the dispatch request construction likewise has no stage-index field or environment contract (`noodle/loop/cook_spawn.go:100-116`). No phase owns changing dispatch/prompt/runtime metadata. Writers therefore cannot reliably run the required pre-yield command, especially after repair/rework creates repeated `factory-issue` or `quality` stages and indexes shift.

   - Lens: Architect + Skeptic
   - Principle: boundary-discipline; prove-it-works
   - Recommendation: add dispatch-owned stage identity to the cook prompt/environment/runtime metadata before requiring writer validation. Prefer the immutable `stage_id` from finding 3, with numeric index only as a compatibility input. Validate that the supplied identity matches the current canonical stage rather than inferring it from a worktree name.

7. **Medium — The locator/control design carries broad redundant state without a copy-safety contract.**

   The locator schema includes identity, capture state/source/time, worktree name/path, local branch, remote branch, merge mode, mainline ref, writer diagnostic commits, runtime branch head, record commit/blob, merge commit, merged record commit/blob, and preservation data (`overview.md:236-250`). It must be stored on stage nodes and copied into merge recovery, pending review, approval, control advancement, migration, close-incomplete, rejection, and request-changes payloads (`overview.md:252-258`). The plan does not define a type-level copy/versioning contract or reduce the schema to authoritative read coordinates. In a dual-write system that already reconstructs nodes positionally, each additional copied field is a new divergence opportunity; missing or stale copies become `ambiguous`/`record_unavailable` and block legitimate completion.

   - Lens: Minimalist + Architect
   - Principle: subtract-before-you-add; boundary-discipline; cost-aware-delegation
   - Recommendation: split authoritative resolution coordinates from writer diagnostics. Persist only the minimum immutable identity plus exact source ref/commit/blob/merge facts needed for validation, and make copies type-required rather than prose requirements. Keep writer-only diagnostics in CLI output or attempt metadata, not in every control/recovery payload.

## What went well

- The canonical split between merge fact and completion authorization is the correct first-principles fix for the prior reducer contradiction. It is much better than late validation inside `advanceAndPersist`.
- The blocked schema is now honest for pre-PR work: branch/PR/head are conditional, empty/null/sentinel values are invalid, and blocker/next-action/partial-work fields are actionable.
- The pure schema / locator boundary / external resolver / pure policy separation is substantially clearer, and the writer CLI is correctly diagnostic rather than authorization.
- The event-order and crash matrices are much more complete, especially around blocking `stage_message`, control advancement, negative outcomes, and post-merge resolver unavailability.
- Migration correctly prohibits direct evidence writing by the reconciler and assigns actual backfill commits to evidence-owning repair/retry stages.

## Lead judgment

| Finding/reviewer claim | Decision | Rationale |
| --- | --- | --- |
| 1. Classification rollout/order-construction inversion | **Accept** | Consensus across all lenses. This is a true dependency inversion and can either deadlock or bypass the gate. |
| 2. Canonical/legacy topology and metadata incompatibility | **Accept** | The existing sync/projection code demonstrably cannot represent the planned inserted topology or preserve canonical-only locator/migration state. |
| 3. Positional `stage_index` as durable identity while inserting stages | **Accept** | This is a foundational data-model defect; it affects pending review, locators, control, and preservation refs. |
| 4. Missing serialized mutation owner/event journal/admission-time migration | **Accept** | The plan asserts serialization and crash evidence that current architecture does not provide; naming a reconciler is not enough. |
| 5. Approved-review schema missing plus unverified retry churn | **Accept, medium** | Correctness is still fail-closed, but restart semantics and resolver-outage behavior are under-specified and operationally costly. |
| 6. Writer stage-index plumbing missing | **Accept, medium** | The CLI contract is real but the dispatch input does not exist and no phase owns it. |
| 7. Locator/control state breadth lacks copy-safety contract | **Accept, medium** | Not every field is unnecessary, but the plan currently relies on prose copying across too many state transitions. |
| Skeptic claim that post-merge authorization is impossible because `worktree.Merge` currently cleans up internally | **Reject as stated; residual folded into finding 4** | The plan explicitly phases a merge-metadata API change, so current signature alone is not proof of impossibility. The valid remainder is the unspecified serialized worker-to-main-loop handoff. |
| Skeptic claim that negative evidence has no preservation guard at all | **Reject as stated; residual folded into finding 3** | The revision does define preservation refs and denial-before-cleanup ordering. The concrete remaining defect is unstable positional ref identity, not absence of the concept. |
| Skeptic claim that pre-PR blocked evidence is not capturable because no target branch/PR exists | **Reject** | This conflates the target-repository implementation branch with the factory-repository delivery-record lineage. A blocked writer can still commit the outer factory record on its stage worktree branch. |
| Minimalist claim that the canonical split should apply only to factory orders | **Reject** | A factory-only reducer branch would create two meanings for the same merge event. The uniform fact/authorization split is conceptually cleaner; its integration cost is real but not a correctness defect. |
| Minimalist claim that migration should be only a synchronous startup transform without durable state | **Reject** | Active/adopted legacy writers can outlive startup, so some deferred migration state is necessary. The accepted problem is missing serialization/topology support, not the existence of migration state. |
| Minimalist recommendation to reset stages in place instead of inserting repair stages | **Reject as a complete solution** | Resetting completed implementation/quality stages in place risks rewriting the completed-history audit the plan is trying to preserve. The positional-identity problem is accepted, but immutable IDs or a different audit-preserving topology design are needed. |
| Minimalist claim that `repair-stage` is control-plane workflow bloat | **Partially reject** | The control plane is a reasonable owner for explicit non-completion decisions. Shared policy code should prevent duplication, but removing operator repair control is not required by the intent. |

## Required revision focus

Do not broaden scope. Revise the plan around four structural prerequisites before implementation:

1. Move deterministic classification/admission validation to the real order-construction boundaries and make it precede enforcement.
2. Redesign canonical/legacy topology synchronization and introduce immutable stage/attempt identity before any inserted repair/migration stage can exist.
3. Define the single serialized mutation owner, crash-durability basis, and merge-worker fact handoff precisely.
4. Only then tighten the smaller writer plumbing, pending-review approval schema, retry backoff, and locator minimization contracts.

The canonical merge/authorization split and the honest blocked schema should be preserved. The next review should focus on whether those two good ideas have been embedded in a coherent runtime topology rather than expanding the evidence schema further.
