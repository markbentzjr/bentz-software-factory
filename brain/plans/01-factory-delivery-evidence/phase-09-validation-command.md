# Phase 9: Own validation composition and dispatch-supplied writer identity

Back to [[plans/01-factory-delivery-evidence/overview]]

## Goal

Give writers a real pre-yield validation command whose identity comes from dispatch, while keeping writer success diagnostic rather than runtime approval.

## Changes

- `noodle/factorydelivery/validation.go`: implement composition that accepts committed bytes/location inputs, invokes pure schema validation, connects locator and resolver outputs, and returns typed combined results.
- `noodle/cmd_factory_delivery.go` and `noodle/root.go`: implement and register `noodle factory-delivery validate <order-id> --stage-id <id> --attempt-id <id>`. Require committed record content, report ordered schema/locator/external issues, exit nonzero on validation failure, exit zero for well-formed negative evidence, and write no canonical state.
- `noodle/loop/cook_spawn.go` and `noodle/loop/util.go`: include immutable stage/attempt identity in writer prompts and `DispatchRequest.EnvVars`; validate that dispatch identity matches the canonical stage before spawning. Hidden index compatibility may only support pre-migration legacy writers.

## Data structures

- `ValidationComposition`: schema result, located committed revision, external snapshot/failure, and ordered combined issues.
- `WriterValidationReport`: writer diagnostic head/record commit, supplied immutable identity, and machine-readable issue codes. Diagnostic only, never durable policy approval.
- `DispatchIdentity`: order ID, stage ID, attempt ID, and current display index for human context.

## Routing

Use Codex with `gpt-5.4`; invoke `go-best-practices` and `testing`.

## Verification

- Static: command, composition, dispatch prompt, and environment tests pass. `record.go` remains free of filesystem, git, network, loop, and scheduler imports.
- Runtime: in a temporary Git worktree, prove validation fails before the record is committed, succeeds after committing valid evidence, reports typed nonzero failure for fabricated sentinels, and does not mutate runtime state.
- Prove repeated task keys do not create ambiguity because the writer receives immutable identity, a mismatched canonical stage/attempt blocks dispatch before spawn, and runtime gate tests never treat CLI success as authorization.
