# Phase 10: Roll out and prove the full pipeline

Back to [[plans/01-factory-delivery-evidence/overview]]

## Goal

Prove the complete implementation, review, recovery, migration, and reflection path, then run the final adversarial review before implementation is considered complete.

## Changes

- `noodle/loop/factory_delivery_integration_test.go`: exercise a real temporary factory worktree across implementation, quality, rework/review when needed, reflection, final completion, validation failure, repair, and recovery.
- `factory/deliveries/README.md`: add the rollout checklist confirming migration support landed before enforcement, active legacy order handling, ownership rules, and the rule that completed historical records remain untouched.
- `brain/audits/2027-01-01-factory-delivery-evidence-adversarial.md`: record the final cross-model adversarial review evidence, findings, and resolution status after implementation.

## Data structures

- `RolloutCase`: active schema-v1 order, active legacy order, migrated active order, blocked/rejected control case, and completed historical delivery. Only active transitions are gated.
- `EndToEndProof`: ordered event sequence, locator used, resolver snapshot kind, repair owner, and backlog adapter result for each case.

## Routing

Use Claude with `claude-opus-4-6` for the final adversarial plan/code review and Codex with `gpt-5.4` for integration-test wiring. Invoke `quality` after implementation.

## Verification

- Static: from `noodle/`, run `go test ./...`, `go vet ./...`, `pnpm check`, and `pnpm build`.
- Runtime: drive the complete temporary-worktree pipeline and verify rejected, blocked, missing, stale, and unverifiable evidence does not merge, advance, emit successful loop completion, or mark the backlog item done; verify repaired accepted evidence does.
- State machine: prove implementation retry, quality retry after `blocked`, implementation rework followed by second quality after `reject`, inserted recovery/decision stages, and denial of `reflect` or final completion before a current accept.
- Migration: prove active legacy orders at `factory-issue`, `quality`, and `reflect`, one untouched completed historical record, durable backfill success, transcript backfill denial, and no rewrite of completed history.
- Events: assert exact ordered sequences for validation failure, merge failure, queued merge success, and final advancement.
- Compatibility: prove an unrelated non-factory order still advances under existing `stage_message` rules.
- Adversarial: use the opposite model's CLI to challenge stage identity, resolver boundaries, crash ordering, filesystem/commit state, record repair ownership, stale PR revisions, rejection/blocked semantics, migration, and all manual bypasses. Resolve findings before implementation completion.
