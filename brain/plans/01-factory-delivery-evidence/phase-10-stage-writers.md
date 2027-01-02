# Phase 10: Make factory stages write the contract

Back to [[plans/01-factory-delivery-evidence/overview]]

## Goal

Have implementation and quality stages write the durable fields they own before yielding. `stage_message` remains scheduler communication, never the only record of evidence or verdict.

## Changes

- `noodle/.agents/skills/factory-issue/SKILL.md`: initialize schema-v1 metadata, use dispatch-supplied stage/attempt identity, record target PR head and exact verification for delivered work, declare provenance applicability, write required source claims, record blocked delivery honestly, commit the record, and run the pre-yield validation command.
- `noodle/.agents/skills/quality/SKILL.md`: update only quality-owned metadata and the review section, use the supplied attempt ID, tie review to current PR head, record typed blocker class/basis, commit the audit update, run validation, and emit a durable `accept`, `reject`, or `blocked` outcome before `stage_yield`.
- `noodle/.agents/skills/quality/references/stage-message-schema.md`: clarify that `stage_message` can block or inform the scheduler but cannot satisfy the delivery-record contract, classify evidence, or override a durable outcome.

## Data structures

- Producer-owned fields are the schema-v1 implementation, blocker/partial-work, and external-provenance sections.
- Reviewer-owned fields are `quality_review.current` with immutable attempt ID, verdict, reviewer, review date, reviewed PR head, evidence summary, typed blocker class/basis, append-only `quality_review.history`, and Markdown review body.
- The pre-yield check is the identity-bearing validation command defined in phase 9.

## Routing

Use Claude with `claude-opus-4-6` for judgment-heavy skill edits and invoke `skill-creator`. Do not alter review standards or weaken existing cross-repository checks.

## Verification

- Static: inspect updated skill instructions against the schema README and ensure every required field has one owner.
- Runtime: use representative implementation and review prompts to check delivered, pre-PR blocked, post-PR blocked, applicable provenance, not-applicable provenance, accepted review, rejected review, and blocked review all produce the intended durable record shape.
- Confirm quality cannot repair implementation/provenance claims, implementation cannot edit reviewer verdicts, the quality event can be omitted without losing the recorded verdict, its presence cannot override structured rejection, and validation runs only after the relevant record commit exists.
