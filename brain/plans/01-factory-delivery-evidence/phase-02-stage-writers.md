# Phase 2: Make factory stages write the contract

Back to [[plans/01-factory-delivery-evidence/overview]]

## Goal

Have implementation and quality stages write the durable fields they own before yielding. `stage_message` remains scheduler communication, never the only record of evidence or verdict.

## Changes

- `noodle/.agents/skills/factory-issue/SKILL.md`: initialize schema-v1 metadata, record target PR head and exact verification, explicitly declare provenance applicability, write the required source claims when applicable, commit the record, and do not claim `delivered` without a PR.
- `noodle/.agents/skills/quality/SKILL.md`: update only the quality-owned metadata and review section, tie the review to the current PR head, commit the audit update, and emit a durable `accept`, `reject`, or `blocked` outcome before `stage_yield`.
- `noodle/.agents/skills/quality/references/stage-message-schema.md`: clarify that `stage_message` can block or inform the scheduler but cannot satisfy the delivery-record contract.

## Data structures

- The producer fields are the schema-v1 `implementation` and `external_provenance` sections.
- The reviewer fields are `quality_review.verdict`, reviewer, review date, reviewed PR head, and evidence summary.

## Routing

Use Claude with `claude-opus-4-6` for judgment-heavy skill edits and invoke `skill-creator`. Do not alter review standards or weaken existing cross-repository checks.

## Verification

- Static: inspect the updated skill instructions against the schema README and ensure every required field has one owner.
- Runtime: use representative implementation and review prompts to check that success, blocked delivery, applicable provenance, not-applicable provenance, accepted review, and rejected review all produce the intended durable record shape.
- Confirm the quality event can be omitted without losing the recorded verdict and that its presence cannot override a structured rejection.
