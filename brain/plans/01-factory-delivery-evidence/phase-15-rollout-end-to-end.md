# Phase 15: Roll out migration and prove blocked, rejected, and crash paths end to end

Back to [[plans/01-factory-delivery-evidence/overview]]

## Goal

Roll out structural foundations, schema-v1 writing, migration, and enforcement in the correct order, then prove the complete system on allowed and denied factory deliveries without absorbing backlog item 2 or weakening negative outcomes.

## Changes

- `noodle/loop` rollout wiring: enforce the dependency order in runtime startup and tests, with structural mutation/identity/topology/classification first, migration second, writer/schema rollout third, and evidence enforcement last. Scheduler output is validated at `consumeOrdersNext`; construction ownership stays with that admission boundary.
- `brain/todos.md`: when implementation begins, keep backlog item 2 as the explicit boundary for temporary probe/artifact storage rather than implementing that store here.
- `noodle/loop` end-to-end integration tests: exercise a factory order from implementation through merge fact, evidence authorization, quality review, reflection, and completion; then exercise blocked implementation, rejected quality, temporary blocked quality retry, implementation repair, resolver outage, ambiguous locator, close-incomplete, migration/writer concurrency, and crash recovery.

## Data structures

- `EndToEndProof`: real temporary repositories, real committed records, fake external resolver failures, ordered canonical/loop event observations, cleanup state, and backlog side-effect assertions.
- `RolloutState`: foundations complete, active-order migration complete, schema-write enabled, then enforcement enabled. There is no permanent legacy fallback.

## Routing

Use Claude with `claude-opus-4-6` for final audit and Codex with `gpt-5.4` for test implementation. Invoke `quality` after implementation.

## Verification

- Static: `go test ./...`, `go vet ./...`, `pnpm check`, and `pnpm build` pass from `noodle/`.
- Runtime: run the full ordered lifecycle with a real temporary factory worktree and committed record. Validate before implementation merge, prove structured merge fact capture, revalidate after merge with a fresh snapshot, validate quality evidence, advance reflection/final completion, and call backlog `done` only after canonical completion authorization.
- Negative runtime proof uses ordered state/event assertions for every critical path in the overview: denied pending-review approval, denied control advancement, no merge enqueue after pre-merge denial, resolver retry backoff, ambiguous locators, close-incomplete ref preservation, migration/writer concurrency, blocking `stage_message`, physical-merge recovery, and crash interleavings.
- Prove implementation `blocked`, quality `reject`, and quality `blocked` preserve negative evidence and support only legal retry/rework/abort/park/close-incomplete paths; none produces `reflect`, successful completion, or backlog `done`. Prove migration happens before enforcement for active legacy orders, completed historical records remain untouched, ordinary orders remain unchanged, and no artifact-store scope is implemented.
