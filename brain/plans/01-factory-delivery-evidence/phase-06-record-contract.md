# Phase 6: Define the durable record contract

Back to [[plans/01-factory-delivery-evidence/overview]]

## Goal

Create one strict, versioned representation for factory delivery evidence and pure validation errors suitable for use at the Noodle boundary.

## Changes

- `noodle/factorydelivery/record.go`: add the typed schema, Markdown frontmatter reader, and pure field-level validation. Reject absent/invalid frontmatter, unknown versions, unknown keys including override keys, duplicate or contradictory values, malformed URLs/dates, empty strings or explicit nulls used as sentinels, and fabricated blocked-delivery references.
- `noodle/factorydelivery/record_test.go`: cover valid implementation-only records, complete accepted records, pre-PR and post-PR blocked implementation records, conditional provenance, migration provenance, typed quality blocker classes, immutable stage/attempt identity, append-only implementation/quality history, and malformed/incomplete records.
- `factory/deliveries/README.md`: document schema version 1, conditional field semantics, immutable implementation stage/attempt identity, blocker/partial-work meanings, provenance examples, the no-override rule, repair ownership, and the durable migration-backfill input format.

## Data structures

- `Record`: version, order identity, current implementation result with immutable stage/attempt identity and verification, append-only implementation outcome history, blocker/partial-work data, provenance applicability/claims, optional migration provenance, optional current/history quality review attempts, and Markdown body.
- `ValidationIssue`: stable field path, machine-readable issue code, and human-readable reason.
- `BlockerClass`: typed implementation and quality blocker classifications defined in the overview.

## Routing

Use Codex with `gpt-5.4` for the typed parser and tests. Keep the validator independent of loop, filesystem, git, network, resolver, and scheduler types.

## Verification

- Static: format and lint the Go package; ensure the schema rejects unknown versions and fields rather than silently accepting them.
- Runtime: unit-test valid, missing, malformed, contradictory, delivered, pre-PR blocked, post-PR blocked, and conditionally applicable records. Confirm quality outcome may be absent before quality and is required by later policy.
- Prove blocked implementation with no branch/PR/head validates without fabricated values, while delivered implementation missing any of those fields fails. Prove YAML decoding uses the existing `yaml.v3` dependency, does not add a second source of truth, and performs no I/O outside reading bytes supplied by the caller.
