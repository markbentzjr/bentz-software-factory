# Phase 7: Roll out and prove the full pipeline

Back to [[plans/01-factory-delivery-evidence/overview]]

## Goal

Prove the complete `factory-issue -> quality -> reflect` path, define treatment of in-flight legacy records, and run the final adversarial review before implementation is considered complete.

## Changes

- `noodle/loop/factory_delivery_integration_test.go`: exercise a real temporary factory worktree across implementation, quality, and final completion, including failure and repair.
- `factory/deliveries/README.md`: add the rollout checklist for active legacy orders, including returning any legacy order already at `reflect` to quality, and the rule that completed historical records remain untouched.

## Data structures

- `RolloutCase`: active schema-v1 order, active legacy order, and completed historical delivery. Only active transitions are gated.

## Routing

Use Claude with `claude-opus-4-6` for the final adversarial plan/code review and Codex with `gpt-5.4` for integration-test wiring. Invoke `quality` after implementation.

## Verification

- Static: from `noodle/`, run `go test ./...`, `go vet ./...`, `pnpm check`, and `pnpm build`.
- Runtime: drive the complete temporary-worktree pipeline and verify rejected/missing evidence does not merge, advance, or mark the backlog item done; verify repaired accepted evidence does.
- Compatibility: prove an active legacy record blocks with a migration diagnostic, a durable backfill can resume it, and completed historical records are not rewritten or loaded as active.
- Adversarial: use the opposite model's CLI to challenge stage identity, crash ordering, filesystem/commit state, stale PR revisions, rejection semantics, and all manual bypasses. Resolve findings before implementation completion.
