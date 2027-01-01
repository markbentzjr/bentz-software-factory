# Phase 2: Make factory stages write the contract

Back to [[plans/01-factory-delivery-evidence/overview]]

## Goal

Have implementation and quality stages write the durable fields they own before yielding. `stage_message` remains scheduler communication, never the only record of evidence or verdict.

## Changes

- `noodle/.agents/skills/factory-issue/SKILL.md`: initialize schema-v1 metadata, record target PR head and exact verification for delivered work, explicitly declare provenance applicability, write required source claims when applicable, record blocked delivery honestly with blocker class/detail/next action/partial-work location, commit the record, and run the post-commit pre-yield validation command. Do not fabricate branch, PR URL, target head, or successful verification for blocked work.
- `noodle/.agents/skills/quality/SKILL.md`: update only quality-owned metadata and the review section, tie the review to the current PR head, record typed blocker class and basis for blocked reviews, commit the audit update, run the post-commit pre-yield validation command, and emit a durable `accept`, `reject`, or `blocked` outcome before `stage_yield`.
- `noodle/.agents/skills/quality/references/stage-message-schema.md`: clarify that `stage_message` can block or inform the scheduler but cannot satisfy the delivery-record contract, classify evidence, or override a durable outcome.

## Data structures

- Producer-owned fields are the schema-v1 implementation, blocker/partial-work, and external-provenance sections.
- Reviewer-owned fields are `quality_review.current` (attempt ID, verdict, reviewer, review date, reviewed PR head, evidence summary, typed blocker class/basis), append-only `quality_review.history`, and the Markdown review body. New retries move the prior current attempt into history rather than editing it.
- The pre-yield check is `noodle factory-delivery validate <order-id> --stage-index <n>`, backed by the composition helper rather than the pure schema validator alone.

## Routing

Use Claude with `claude-opus-4-6` for judgment-heavy skill edits and invoke `skill-creator`. Do not alter review standards or weaken existing cross-repository checks.

## Verification

- Static: inspect the updated skill instructions against the schema README and ensure every required field has one owner.
- Runtime: use representative implementation and review prompts to check delivered, pre-PR blocked, post-PR blocked, applicable provenance, not-applicable provenance, accepted review, rejected review, and blocked review all produce the intended durable record shape.
- Confirm quality cannot repair implementation/provenance claims, implementation cannot edit reviewer verdicts, the quality event can be omitted without losing the recorded verdict, its presence cannot override a structured rejection, and the validation command runs only after the relevant record commit exists.
