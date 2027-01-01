# Phase 3: Define the factory-order state policy

Back to [[plans/01-factory-delivery-evidence/overview]]

## Goal

Decide which evidence state each factory transition needs before it can advance, using an explicit milestone state machine rather than an exact adjacency rule.

## Changes

- `noodle/factorydelivery/policy.go`: define the pure policy for a factory order's stage history, current task key, parsed record, locator status, and resolution snapshot. Implement the milestone order implementation-delivery -> quality-acceptance -> reflection/final-completion while allowing repeated implementation/quality stages and inserted recovery/decision stages.
- `noodle/factorydelivery/policy_test.go`: table-test implementation retry, quality retry after `blocked`, required rework after `reject`, inserted recovery/decision stages, stale quality after rework, ordinary orders, missing fields, and denial of `reflect` or final completion before a current accept.

## Data structures

- `Transition`: current task, proposed next task, stage history, and whether the order is completing.
- `Decision`: `allow`, `repair_required`, `park_for_decision`, or `unverified`, plus ordered validation/resolution issues.
- `ResolutionSnapshot`: resolver-observed PR head, typed per-reference results, resolver detail, and observation time. The policy package defines this pure input type; phase 4 produces values at the boundary.

## Routing

Use Codex with `gpt-5.4`. Keep policy deterministic and independent of I/O; use `boundary-discipline` and `foundational-thinking`.

## Verification

- Static: package tests and vet pass; the policy has no dependency on event logs, filesystem, git, GitHub, network, or runtime state.
- Runtime: table-test that only factory-stage transitions invoke evidence requirements and all unrelated orders preserve current behavior.
- Confirm a current `accept` is the only quality outcome that authorizes `reflect` or final completion, while `reject` and `blocked` remain durable inputs to retry/rework/abort/park/close-incomplete decisions.
