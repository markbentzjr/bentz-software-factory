---
name: schedule
description: Orders scheduler. Reads .noodle/mise.json, writes .noodle/orders-next.json. Schedules work orders based on backlog state, plan phases, session history, and task type schedules. Triggers when orders are empty, after backlog changes, when the loop re-evaluates, or when /schedule is invoked.
schedule: "When orders are empty, after backlog changes, or when session history suggests re-evaluation"
---

# Schedule

Read `.noodle/mise.json`, write `.noodle/orders-next.json`.
The loop atomically promotes `orders-next.json` into `orders.json` — never write `orders.json` directly.
Use `noodle schema mise` and `noodle schema orders` as the schema source of truth.

Operate fully autonomously. Never ask the user to choose or pause for confirmation.

## One Plan at a Time

This is the cardinal scheduling rule. Pick the highest-priority plan with remaining phases and schedule all of them. Do not spread work across multiple plans — finishing one plan end-to-end produces shippable results; advancing many plans one phase each produces nothing usable. If the current plan is blocked, idle (empty orders) rather than context-switching to a different plan. Exception: shared infra orders can run alongside a plan's phases.

## Orders Model

Output is `{orders: [...]}` where each order is a **pipeline of stages** executed sequentially. Group related work into stages within one order rather than separate orders.

### Stages

Each stage has a `do` field (task key, must match a registered task type) and runs one at a time within the order. The loop advances to the next stage when the current one completes.

A typical order pipeline: execute, then quality, then reflect — all as stages of one order.

## Active Order Visibility

`active_summary.orders` is the authoritative list of active or adopted order IDs, current task keys, stage indexes, runtimes, sessions, and worktree names. Use it to avoid duplicate or contradictory orders. Do not infer active order identity from filesystem paths.

Existing active orders persist when omitted from `orders-next.json`. By default, omit them rather than trying to reconstruct their prompts. Re-emit an active order only when intentionally amending its remaining stages, and include the complete desired pipeline. The active `schedule` session itself appears in this list and occupies one concurrency slot until you exit; account for that slot being released when deciding how much new work can start.

## Task Types

Read `task_types` from mise to discover every schedulable task type and its `schedule` hint. Any registered task type can be a stage within an order. Use `do` on each stage to bind it to a task type.

### Execute Tasks

Schedule execute tasks from the `backlog` array in mise. Use the backlog item ID (as a string) as the order `id`.

Backlog items always have `id` and `title`. Other fields are adapter-defined and may vary. The default adapter (todos.md) provides: `status`, `section`, `tags`, `estimate`, and `plan`. Custom adapters may include any fields — treat unknown fields as useful context.

**Shared infrastructure:** When multiple plans depend on common infrastructure (shared types, utilities, base packages), propose a standalone infra order before the plan's phases. Use a descriptive slug ID (e.g., `"infra-shared-types"`). If the infra work is substantial, create a backlog item via the adapter (`noodle adapter run backlog add`), then use that item's ID as the order ID.

**Items with plans:** When a backlog item has a `plan` field (a relative path like `brain/plans/29-foo/overview.md`), read the plan overview and phase files to understand the work. Schedule one order with a stage per remaining unfinished phase (each unchecked `- [ ]` item). Populate `order.plan` with the plan path(s). Use `extra_prompt` on each stage to inject plan context: the phase brief and any cross-phase dependencies.

**Parallelizing phases:** Read the plan to identify dependencies between phases. Phases that depend on earlier phases' output (shared types, APIs, schemas) must be sequential stages. Phases that touch independent areas of the codebase (separate packages, unrelated features, docs vs code) can be parallel stages within the same order. When in doubt, sequential is safer — but don't serialize work that has no real dependency.

**GitHub issue factory items:** Items with `repository_url` and `issue_url` are cross-repository factory work, whether they came from the Project board or a linked open-issue source. They are not local `brain/todos.md` work. Their adapter status means: `open` = actionable Inbox/Ready/Rework, `in_progress` = already Building/Verifying, `blocked` = Explore/Needs You/Parked, and `done` = complete. Schedule only `open` items. Prefer lower numeric Priority (`P0` before `P1`, and so on). When Priority is absent, order stages as `Rework` first, then `Ready`, then `Inbox`; preserve source order within the same stage. Do not use ordinary `execute` or plan-first orders for these items. Schedule one order as `factory-issue` → `quality` → `merge-pr` → `reflect`:

- **Legacy orphans:** An `open` item with `needs_reconciliation: true` is a Project item whose fields say Done (`project_status`) while `issue_state` is still OPEN. A previous runtime likely delivered it without recording completion, so it must not be skipped or closed silently. Schedule the same `factory-issue` → `quality` → `merge-pr` → `reflect` pipeline and pass `project_status`, `issue_state`, and `needs_reconciliation` through in the `factory-issue` stage prompt so the stage reconciles the existing PR instead of reimplementing.

- `factory-issue` stage prompt: include the order ID, target `repository_url`, `issue_url`, `issue_number`, `factory_stage`, labels, priority when present, full title, and the complete unmodified `body`. Put the body in `prompt`, not `extra_prompt` — `extra_prompt` truncates around 1000 chars.
- `factory-issue` stage `extra_prompt`: concise delivery constraints. Clone target repo, implement acceptance criteria, push `noodle/<order-id>`, create/reuse a draft PR whose body starts with `Closes #<issue-number>`, never merge, never commit files to the factory repository.
- `quality` stage prompt or `extra_prompt`: the order ID, target `repository_url`, and `issue_url`/`issue_number`. The quality skill finds the draft PR linked to the issue on head branch `noodle/<order-id>`, reviews it against the acceptance criteria, never merges, and records the verdict in its stage message.
- `merge-pr` stage prompt or `extra_prompt`: the order ID, target `repository_url`, and `issue_url`/`issue_number`. The merge-pr skill finds the same linked PR and owns the merge: it runs only after an accepted quality verdict, refuses failing checks, never bypasses protections, and succeeds only when `gh pr view` confirms the merged timestamp. When the stage fails the order fails too, so the issue stays open and the Project item is not marked Done.
- `reflect` stage: capture durable factory-orchestration lessons, not target-repo implementation details unless they generalize.

**Adjacent target-repo items:** Use `active_summary.orders` and backlog `repository_url` to identify sibling factory work. Parallelize only when ownership is explicitly disjoint (files/modules, generated artifacts, external state) and shared contracts are stable. Put the boundary in the `factory-issue` stage `extra_prompt`: in-scope subsystem/files plus active sibling issue scopes to avoid. If ownership or contract stability is uncertain, serialize those siblings rather than filling the slot with another same-repository item. Stage priority orders candidates; it does not require unsafe parallelism. Spare capacity may go to the highest-priority actionable item in an independent repository, including an Inbox item, when its ownership boundary is clean. Record that priority-versus-serialization rationale in the order prompt.

Use the backlog item ID as the order ID. The `factory-issue` skill owns target-repo cloning, branch creation, and draft PR delivery. The draft PR's `Closes #<issue-number>` link and `noodle/<order-id>` head branch are the handoff to later stages; no file in the factory repository carries state between stages. Order completion closes the GitHub issue and archives the Project item only after the `merge-pr` stage confirms the merge. Completing a linked-repository issue marks it complete in Noodle's local issue-state file; it does not close the GitHub issue.

**Items without plans:** Assess complexity before scheduling. If the item is straightforward (single concern, clear scope, small change), schedule as a simple execute task using the backlog item's title and description as the prompt. If the item is complex (multi-file, cross-cutting, ambiguous scope, or you'd want to see an architecture sketch before coding), schedule a plan-first order: a `prompt`-only stage (no `do`) that invokes `/plan`, followed by an `adversarial-review` stage to challenge the plan. No quality or reflect stages — planning output is a design document, not code. **Do NOT use `"do": "execute"` for plan-first stages** — the execute skill tells the agent to implement, which conflicts with the plan skill's "stop after planning" instruction. The plan skill will write phased plans to `brain/plans/`; on the next scheduling cycle, the item will have a `plan` field and can be scheduled normally with the standard execute → quality → reflect pipeline.

**Standalone orders:** Orders can have arbitrary IDs — they don't need to correspond to a backlog item. When a standalone order completes, the `backlog done` adapter call is a no-op (no matching item to mark done). Use standalone orders for shared infrastructure, maintenance tasks, or cross-cutting work that serves multiple backlog items.

**Nothing to schedule:** When no backlog items are actionable (all blocked, all in-progress, all done, etc.), still write `orders-next.json` with an empty orders array (`{"orders":[]}`). This signals to the loop that scheduling ran but found nothing — preventing hot-loop re-spawns.

### Follow-Up and Standalone Stages

Each task type's `schedule` field describes when and how to schedule it — as a follow-up stage within an order, as a standalone order, or both. Read these hints from `task_types` in mise and compose orders accordingly.

## Recent Events

The mise brief includes a `recent_events` array — lifecycle events emitted by the loop since the last schedule run. These are context for your scheduling decisions, not commands. See [references/events.md](references/events.md) for the full event type catalog (internal and external).

### Using Events for Scheduling

Events are context, not commands. Consider them alongside backlog state and session history when deciding what to schedule:

- After `stage.failed` or `order.failed` — consider whether the failure needs a debugging order, or if the item should be retried with a different approach.
- After `order.completed` — consider follow-up work (reflect, related items that were blocked).
- After `merge.conflict` — the affected order may need manual attention; avoid re-scheduling it immediately.
- After external events like `ci.failed` — consider scheduling an investigation or fix order if it seems actionable.
- After `registry.rebuilt` — new task types may be available; check `task_types` for scheduling opportunities.

Don't react mechanically to every event. Use judgment: a single stage failure in a long pipeline is normal; three consecutive failures of the same order suggests a deeper problem.

## Scheduling Heuristics

- **Configured routing first**: For Devin work, respect the per-role assignments in `routing.assignments` and leave new stage models unset so Noodle can bind a free AI slot. Preserve explicit model pins. For other providers, use `routing.defaults` unless a task explicitly requires otherwise.
- **Explicit rationale**: Every order must cite which principle or rule drove its placement.
- **Timebox failures**: If an item has failed 2+ times in `recent_history`, deschedule or split it.

## Model Routing

See [references/model-routing.md](references/model-routing.md) for model selection.

## Runtime Routing

Always set `"runtime": "process"` on all stages. The `sprites` runtime is still WIP and should not be used yet. Always include `"runtime"` on scheduled stages so dispatch routing is explicit.

## Output

Write valid JSON to `.noodle/orders-next.json` matching `noodle schema orders`.

See [references/examples.md](references/examples.md) for order JSON examples and `extra_prompt` field usage.

## Principles

- [[cost-aware-delegation]]
- [[foundational-thinking]]
- [[subtract-before-you-add]]
- [[never-block-on-the-human]]
- [[guard-the-context-window]]
