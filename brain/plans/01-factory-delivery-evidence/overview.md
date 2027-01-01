---
id: 01-factory-delivery-evidence
created: 2027-01-01
status: active
---

# Factory delivery evidence gate

## Context

The `factory-issue` stage writes a Markdown delivery record, then the `quality` stage appends its review and emits a `stage_message`. Noodle currently advances from stage completion without checking that the record contains either contribution. A later `reflect` stage may not have the earlier conversation, and `stage_message` is session-scoped. The durable audit record must therefore become the source of truth and advancement must validate it.

## Scope

Included:

- Define and validate a versioned, machine-readable contract in the existing `factory/deliveries/<order-id>.md` file.
- Require implementation evidence and an explicit external-provenance applicability decision before leaving `factory-issue`.
- Require a durable quality outcome before leaving `quality`; only `accept` permits the pipeline to continue.
- Apply the same gate to normal completion, manual advancement, pending-review approval, merge completion, and crash recovery.
- Fail closed for factory orders with absent, malformed, stale, or incomplete records.

Explicitly excluded:

- Persisting screenshots, probe logs, and other temporary artifacts. That is backlog item 2. This plan requires durable references for gate-critical claims but does not add an artifact store.
- Changing quality-review judgment criteria, GitHub merge policy, or the meaning of `stage_message` for non-factory orders.
- Retroactively inventing evidence or review outcomes for completed historical deliveries.

## Durable record contract

Keep one Markdown file as the canonical record. Add strict YAML frontmatter under a versioned `factory_delivery` key; keep detailed review notes in the existing Markdown sections. Do not create a second authoritative sidecar.

Required fields before the `factory-issue` stage can advance:

- `schema_version: 1` and matching `order_id`.
- Issue URL, target repository URL, implementation branch, pull-request URL, and target PR head commit.
- `status: delivered`. A blocked delivery remains blocked and cannot advance to quality.
- At least one verification entry with the exact command or check, its result, and a durable evidence reference, such as a target-repository path at the recorded commit, CI run, or committed fixture. A bare claim such as "tests passed" or a `%TEMP%` path is not evidence.
- `external_provenance.applicability` set to `applicable` or `not_applicable`, with a rationale in either case.
- When applicable, one or more claim records with exact authoritative URL, verification date or durable capture, scoped object, claim, what the source establishes, and any conflict resolution needed.

Required before the `quality` stage can advance:

- All implementation and provenance fields above remain valid.
- A non-empty `## Quality Review` section and structured `quality_review` fields for verdict (`accept`, `reject`, or `blocked`), reviewer, review date, reviewed PR head, and concise evidence summary.
- `quality_review.reviewed_head` must match the implementation PR head. Only `accept` advances. `reject` and `blocked` are durable outcomes, but keep the order at quality/rework.
- Existing quality details remain in the Markdown body, including acceptance assessment, verification/check classification, adjacent-PR assessment, and concerns.

The validator checks presence, shape, references, stage applicability, and matching revisions. It does not certify that an agent's evidence or judgment is truthful; the quality skill remains responsible for reviewing substance.

The gate reads the committed delivery record at the active factory worktree's branch head, not an event payload, prior-session transcript, or uncommitted file. The cross-repository implementation revision is distinct from the factory worktree commit containing the audit record.

## Design choices

Three approaches were considered:

1. **Chosen: versioned YAML frontmatter in the current Markdown record.** It keeps one durable file, uses the YAML library already in Noodle, preserves the readable narrative, and gives the runtime a strict boundary to validate.
2. **JSON sidecar plus Markdown report.** This is easy to parse, but creates two files that can disagree and complicates atomic updates.
3. **Validate Markdown headings or skill instructions only.** This is easy to introduce, but headings and prompts cannot reliably enforce typed applicability, verdicts, or revision matching. It does not meet the structural requirement.

The gate is stage-aware because implementation provenance is recorded by `factory-issue`, while the quality outcome does not exist until `quality` finishes. Factory orders must use the `factory-issue -> quality -> reflect` pipeline in that order. The final order-completion boundary also rechecks the complete contract.

## Failure behavior

Missing, unreadable, uncommitted, malformed, unsupported-version, mismatched-order, stale-PR-head, or incomplete evidence blocks transition. Return a diagnostic naming the record path and missing/invalid field. Park the current stage for scheduler review, preserve its worktree for repair, and do not emit a successful `stage.completed`, initiate a merge, advance the stage, or mark the backlog item done. If recovery discovers a merge that already completed before the gate ran, leave that merge intact but do not replay stage/order completion until the record is repaired. Revalidate on every resume. Do not fall back to `stage_message` or transcript content.

`control advance`, pending-review approval, queued merge completion, and recovery must not bypass the gate. Repair the durable record and retry; there is no unlogged override in this scope. A structurally valid `reject` or `blocked` quality result also prevents advancement and routes to the existing rework/decision path.

## Compatibility and migration

- Do not retain a permissive legacy Markdown parser or silently infer fields from `stage_message`.
- Completed historical records remain unchanged and are not re-reviewed solely to add frontmatter.
- Any in-flight legacy factory order encountered after rollout fails closed until its record is upgraded from durable artifacts. If it is already at `reflect`, return it to quality or insert a quality retry before it can advance. If its quality result cannot be established durably, rerun quality. Never backfill from an ephemeral transcript.
- New and reworked factory deliveries write schema version 1 before yielding. No order containing `factory-issue` may omit or reorder the subsequent quality review.

## Constraints and principles

- Keep validation at the stage-completion boundary and keep the schema/policy logic pure. Apply [[principles/boundary-discipline]] and [[principles/encode-lessons-in-structure]].
- Validate before merge and again at the shared advancement boundary so manual and recovery paths cannot skip checks. Apply [[principles/prove-it-works]] and [[principles/serialize-shared-state-mutations]].
- Migrate the factory and quality writers to the single contract instead of preserving legacy fallbacks. Apply [[principles/migrate-callers-then-delete-legacy-apis]] and [[principles/redesign-from-first-principles]].
- Noodle already depends on `gopkg.in/yaml.v3`. Preserve Windows path behavior and avoid assuming a Unix-only shell.

## Applicable skills

Implementers should use `go-best-practices` and `testing` for the Go gate and test work, `skill-creator` for changes to the `factory-issue` and `quality` skills, and `quality` to review the completed implementation. Use `plan` only if the accepted scope changes enough to require replanning.

## Phases

1. [[plans/01-factory-delivery-evidence/phase-01-record-contract]]
2. [[plans/01-factory-delivery-evidence/phase-02-stage-writers]]
3. [[plans/01-factory-delivery-evidence/phase-03-stage-policy]]
4. [[plans/01-factory-delivery-evidence/phase-04-normal-completion-gate]]
5. [[plans/01-factory-delivery-evidence/phase-05-control-path-gate]]
6. [[plans/01-factory-delivery-evidence/phase-06-recovery-gate]]
7. [[plans/01-factory-delivery-evidence/phase-07-rollout-and-end-to-end-proof]]

Phase 1 establishes the contract. Phases 2 and 3 depend on phase 1 and touch disjoint areas, so they may proceed in parallel. Phase 4 depends on both. Phases 5 and 6 depend on phase 4 and may proceed independently of each other. Phase 7 depends on all prior phases.

## Acceptance criteria

- A factory implementation cannot advance without a committed schema-v1 record containing delivery, verification, and explicit external-provenance applicability data.
- Applicable external claims require their source and scope fields; not-applicable claims require a rationale and cannot carry a contradictory claim list.
- A quality stage cannot advance without a structured outcome tied to the current PR head and a non-empty durable review section; only `accept` passes.
- Missing, malformed, stale, and legacy-only evidence fails closed with an actionable diagnostic and causes no new merge, stage completion, or backlog completion. A merge already complete before crash recovery is preserved, but recovery cannot advance the order without valid evidence.
- Normal completion, manual control, pending-review approval, merge queue, and crash-recovery paths enforce the same result.
- Unrelated task pipelines and ordinary `stage_message` behavior remain unchanged.
- Tests exercise both allowed and denied paths end to end, including no `stage.completed` or backlog `done` on rejection.

## Verification

For implementation, run focused package and loop tests first, then from `noodle/` run `go test ./...`, `go vet ./...`, `pnpm check`, and `pnpm build`. Integration tests must exercise a real temporary factory worktree and committed record, not just a parser fixture. Also verify that a non-factory order still advances under its existing `stage_message` rules.

## Design review status

Self-review has addressed the main bypass risks: validation before a merge, validation at the shared advancement boundary, strict handling of force-advance and recovery, stage-specific evidence requirements, and no transcript fallback. A cross-model adversarial review remains to be run before implementation because neither `claude` nor `codex` is available in this session's PATH.
