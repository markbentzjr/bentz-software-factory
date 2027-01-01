# Phase 3: Define classification and the factory-order state policy

Back to [[plans/01-factory-delivery-evidence/overview]]

## Goal

Classify factory stages authoritatively and decide which evidence state each factory transition needs before it can advance, using an explicit milestone state machine rather than an exact adjacency rule.

## Changes

- `noodle/factorydelivery/classification.go`: implement the deterministic classifier and validation for `factory_stage_class` values, exact task/skill shapes, legacy active-order mapping, repeated implementation/quality stages, recovery stages, scheduler-decision stages, and fail-closed unknown or mismatched stages.
- `noodle/factorydelivery/policy.go`: define the pure policy for a factory order's classified stage history, current transition, parsed record, locator status, and resolution snapshot. Implement the milestone order implementation-delivery -> quality-acceptance -> reflection/final-completion while allowing legal repeated implementation/quality stages and inserted recovery/decision stages.
- `noodle/factorydelivery/policy_test.go`: table-test classification and transitions for implementation retry, repair, rework, quality retry after a permitted temporary blocker, required implementation repair after missing implementation evidence, required rework after `reject`, inserted recovery/decision stages, stale quality after rework, unknown/misnamed stages, ordinary orders, missing fields, and denial of `reflect` or final completion before a current accept.

## Data structures

- `StageClass`: implementation, implementation repair/rework, quality, quality retry, reflect, recovery, or scheduler decision, plus invalid/unknown classification.
- `Transition`: current classified task, proposed next task, classified stage history, and whether the order is completing.
- `Decision`: `allow`, `repair_required`, `park_for_decision`, or `unverified`, plus ordered validation/resolution issues.
- `ResolutionSnapshot`: resolver-observed PR head, typed per-reference results, resolver detail, and observation time. The policy package defines this pure input type; phase 4 produces values at the boundary.

## Routing

Use Codex with `gpt-5.4`. Keep classification and policy deterministic and independent of I/O; use `boundary-discipline` and `foundational-thinking`.

## Verification

- Static: package tests and vet pass; classification/policy have no dependency on event logs, filesystem, git, GitHub, network, or runtime state.
- Runtime: table-test that only factory-stage transitions invoke evidence requirements and all unrelated orders preserve current behavior.
- Confirm a current `accept` is the only quality outcome that authorizes `reflect` or final completion, direct quality retry is limited to typed temporary blocker classes, missing implementation evidence requires implementation repair, and `reject`/`blocked` remain durable inputs to retry/rework/abort/park/close-incomplete decisions.
