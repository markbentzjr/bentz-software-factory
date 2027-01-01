# Phase 5: Own validation composition and the writer CLI

Back to [[plans/01-factory-delivery-evidence/overview]]

## Goal

Separate pure validation from boundary composition and give writers a real command that validates the committed record before yield without letting writer self-report become runtime approval.

## Changes

- `noodle/factorydelivery/validation.go`: implement the composition surface that accepts committed bytes/location inputs, invokes pure schema validation, connects locator and resolver outputs, and returns a typed combined result. Keep policy pure and keep git/network operations outside `record.go`.
- `noodle/cmd_factory_delivery.go` and `noodle/root.go`: implement and register `noodle factory-delivery validate <order-id> --stage-index <n>`. The command runs from the writer's factory worktree, requires the record commit to exist, validates the committed head, reports ordered schema/locator/external issues, exits nonzero on validation failure, exits zero for well-formed negative evidence outcomes, and writes no canonical runtime state.
- `noodle/cmd_factory_delivery_test.go`: cover command wiring, missing record, uncommitted-only record, valid committed head, schema failure, locator failure, resolver unavailability, and proof that the command does not mutate runtime state.

## Data structures

- `ValidationComposition`: schema result, located committed revision, external snapshot/failure, and ordered combined issues.
- `WriterValidationReport`: writer diagnostic head/record commit plus machine-readable issue codes; diagnostic only, never durable policy approval.

## Routing

Use Codex with `gpt-5.4`; invoke `go-best-practices` and `testing`.

## Verification

- Static: focused command/composition tests and vet pass. `record.go` remains free of filesystem, git, network, loop, and scheduler imports.
- Runtime: in a temporary git worktree, prove validation fails before the record is committed, succeeds after committing valid evidence, and reports nonzero typed failure for blocked records with fabricated branch/PR/head sentinels.
- Prove the CLI composes schema, locator, and resolver validation without moving boundary behavior into the pure validator, and runtime gate tests do not treat CLI success as authorization.
