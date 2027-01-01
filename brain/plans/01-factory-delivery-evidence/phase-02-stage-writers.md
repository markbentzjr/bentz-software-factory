# Phase 2: Make factory stages write the contract

Back to [[plans/01-factory-delivery-evidence/overview]]

## Goal

Have implementation and quality stages write the durable fields they own before yielding. `stage_message` remains scheduler communication, never the only record of evidence or verdict.

## Changes

- `noodle/.agents/skills/factory-issue/SKILL.md`: initialize schema-v1 metadata, record target PR head and exact verification, explicitly declare provenance applicability, write required source claims when applicable, record blocked delivery honestly, commit the record, and run the pre-yield validation check. Do not claim `delivered` without a PR.
- `noodle/.agents/skills/quality/SKILL.md`: update only quality-owned metadata and the review section, tie the review to the current PR head, commit the audit update, run the pre-yield validation check, and emit a durable `accept`, `reject`, or `blocked` outcome before `stage_yield`.
- `noodle/.agents/skills/quality/references/stage-message-schema.md`: clarify that `stage_message` can block or inform the scheduler but cannot satisfy the delivery-record contract or override a durable outcome.

## Data structures

- Producer-owned fields are the schema-v1 implementation and external-provenance sections.
- Reviewer-owned fields are `quality_review.verdict`, reviewer, review date, reviewed PR head, evidence summary, and the Markdown review body.
- The pre-yield check is `noodle factory-delivery validate <order-id> --stage <task-key>` or the shared helper behind it. It reports schema/ownership failures and unresolved external references without treating writer self-report as policy approval.

## Routing

Use Claude with `claude-opus-4-6` for judgment-heavy skill edits and invoke `skill-creator`. Do not alter review standards or weaken existing cross-repository checks.

## Verification

- Static: inspect the updated skill instructions against the schema README and ensure every required field has one owner.
- Runtime: use representative implementation and review prompts to check that delivered, blocked implementation, applicable provenance, not-applicable provenance, accepted review, rejected review, and blocked review all produce the intended durable record shape.
- Confirm quality cannot repair implementation/provenance claims, implementation cannot edit reviewer verdicts, the quality event can be omitted without losing the recorded verdict, and its presence cannot override a structured rejection.
