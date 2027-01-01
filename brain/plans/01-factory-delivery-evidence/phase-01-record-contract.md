# Phase 1: Define the durable record contract

Back to [[plans/01-factory-delivery-evidence/overview]]

## Goal

Create one strict, versioned representation for factory delivery evidence and pure validation errors suitable for use at the Noodle boundary.

## Changes

- `noodle/factorydelivery/record.go`: add the typed schema, Markdown frontmatter reader, pure field-level validation, and the shared pre-yield validation helper used by writers and runtime callers. Reject absent/invalid frontmatter, unknown versions, unknown keys including override keys, duplicate or contradictory values, and malformed URLs/dates where format validation applies. Require durable evidence references for delivered implementation verification, while allowing an implementation `blocked` status with blocker details and partial evidence.
- `noodle/factorydelivery/record_test.go`: cover valid implementation-only records, complete accepted records, blocked implementation records, conditional provenance, migration provenance, and malformed/incomplete records.
- `factory/deliveries/README.md`: document schema version 1, field meanings, examples for applicable and not-applicable provenance, the no-override rule, the repair ownership matrix, and the durable migration-backfill input format.

## Data structures

- `Record`: version, order identity, implementation result and verification, provenance applicability/claims, optional migration provenance, optional quality review, and the Markdown body.
- `ValidationIssue`: stable field path, machine-readable issue code, and human-readable reason, so runtime failures can identify exactly what to repair.

## Routing

Use Codex with `gpt-5.4` for the typed parser and tests. Keep the validator independent of loop, filesystem, git, network, and scheduler types.

## Verification

- Static: format and lint the Go package; ensure the schema rejects unknown versions and fields rather than silently accepting them.
- Runtime: unit-test valid, missing, malformed, contradictory, blocked, and conditionally applicable records. Confirm a quality outcome may be absent before quality and is required by later policy.
- Prove YAML decoding uses the existing `yaml.v3` dependency, does not add a second source of truth, and performs no I/O outside reading the bytes supplied by the caller.
