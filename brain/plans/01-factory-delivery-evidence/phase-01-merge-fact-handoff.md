# Phase 1: Return structured merge facts across the worker boundary

Back to [[plans/01-factory-delivery-evidence/overview]]

## Goal

Make merge workers pure Git/result producers and give the main-loop mutation owner enough structured information to emit exactly one canonical merged-locator capture plus merge fact.

## Changes

- `noodle/worktree/commands_merge.go`: add a detailed merge result API that captures integration ref, pre/post integration heads, source ref/head, and cleanup status before source refs can disappear. Keep the existing physical merge lock.
- `noodle/loop/merger.go` and `noodle/loop/cook_merge.go`: extend `MergeRequest`/`MergeResult` so workers receive order/stage/attempt identity plus an already-durable pre-merge locator reference and return typed success, failure, or ambiguity without touching canonical state.
- `noodle/loop/merge_cycle.go` and focused tests: drain worker facts on the main loop and pass them into the mutation executor for both queued and direct merge paths. The executor's `merge_completed` payload carries the full merged locator version, making that event the canonical merged-locator capture as well as the merge fact.

## Data structures

- `MergeOutcome`: integration ref, pre/post integration heads, source ref/head, cleanup status, and typed ambiguity detail.
- `MergeWorkerFact`: immutable order/stage/attempt identity, pre-merge locator reference, merge outcome, optional merged record coordinates, and worker diagnostic detail.
- `MergeWorkerFailure`: conflict, non-conflict failure, no landed merge, or ambiguous landed state.

## Routing

Use Claude with `claude-opus-4-6` because worker ownership and crash boundaries are easy to get wrong. Invoke `go-best-practices` and `testing`.

## Verification

- Static: worktree, merge queue, and merge-cycle tests pass; worker code has no reducer or canonical snapshot dependency.
- Runtime: temporary repositories prove local and remote merge outcomes capture heads before cleanup. Prove queued and direct paths emit one `merge_completed` through the main-loop executor and never require workers to resolve a locator reference that is not already durable.
- Crash-inject after physical merge but before result drain. Recovery must use persisted pre-merge integration/source coordinates and fail closed when landed state is ambiguous.
