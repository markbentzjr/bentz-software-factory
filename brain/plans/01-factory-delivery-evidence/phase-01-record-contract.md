# Phase 1: Define the durable record contract

Back to [[plans/01-factory-delivery-evidence/overview]]

## Goal

Create one strict, versioned representation for factory delivery evidence and pure validation errors suitable for use at the Noodle boundary.

## Changes

- `noodle/factorydelivery/record.go`: add the typed schema, Markdown frontmatter reader, and field-level validation. Reject absent/invalid frontmatter, unknown versions, unknown keys, duplicate or contradictory values, and malformed URLs/dates where format validation applies. Require every verification entry to point to durable evidence such as a repository path at the recorded commit, a CI run, or a committed fixture.
- `noodle/factorydelivery/record_test.go`: cover valid implementation-only records, complete accepted records, conditional provenance, and malformed/incomplete records.
- `factory/deliveries/README.md`: document schema version 1, field meanings, examples for applicable and not-applicable provenance, and the distinction between record evidence and attached artifacts.

## Data structures

- `Record`: version, order identity, implementation result and verification, provenance applicability/claims, optional quality review, and the Markdown body.
- `ValidationIssue`: stable field path plus human-readable reason, so runtime failures can identify exactly what to repair.

## Routing

Use Codex with `gpt-5.4` for the typed parser and tests. Keep the validator independent of loop, filesystem, and scheduler types.

## Verification

- Static: format and lint the Go package; ensure the schema rejects unknown versions and fields rather than silently accepting them.
- Runtime: unit-test valid, missing, malformed, contradictory, and conditionally applicable records. Confirm a quality outcome may be absent before quality and is required by later policy.
- Prove YAML decoding uses the existing `yaml.v3` dependency and does not add a second source of truth.
