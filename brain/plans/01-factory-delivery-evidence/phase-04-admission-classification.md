# Phase 4: Validate and stamp factory classification at admission boundaries

Back to [[plans/01-factory-delivery-evidence/overview]]

## Goal

Move deterministic factory-stage classification to the real construction and topology-mutation boundaries before any enforcement depends on it, without changing the compact scheduler wire shape.

## Changes

- `noodle/factorydelivery/classification.go`: implement the pure classifier, construction-context rules, audit-subclass validation, `factory_unclassified` result, and legacy mapping table. Detect factory shape anywhere in the topology; allow only explicit `recovery` or `scheduler_decision` preludes before a unique initial implementation stage, and fail closed on unsupported leading stages rather than treating the order as ordinary work.
- `noodle/loop/orders.go`: validate scheduler output in `consumeOrdersNext` after expansion and before promotion. Read explicit classification from the existing stage `extra.factory_stage_class` metadata rather than adding unknown top-level compact keys, compare active-order amendments against canonical topology, and route invalid output to the scheduler-repair path without admission.
- `noodle/loop/control_orders.go` and `noodle/loop/control_scheduler.go`: validate enqueue/edit/add-stage inputs before mutation, require explicit classes for repair/rework/quality-retry/decision stages, and reject factory-shaped ambiguity instead of treating it as non-factory.

## Data structures

- `StageClass`: implementation, implementation repair/rework, quality, quality retry, reflect, recovery, scheduler decision, invalid, or factory-unclassified.
- `AdmissionContext`: initial order construction, scheduler amendment, terminal-order replacement, control enqueue/edit/add-stage, repair insertion, migration insertion, or legacy bootstrap.
- `ClassificationIssue`: stable code, stage identity or input position, declared class, observed shape, and repair hint.
- `FactoryOrderShape`: factory marker presence, first evidence-stage identity, permitted explicit prelude, and any contradictory or unsupported leading-stage issue.

## Routing

Use Codex with `gpt-5.4` for deterministic classifier implementation and Claude with `claude-opus-4-6` to review boundary placement. Invoke `go-best-practices` and `testing`.

## Verification

- Static: classifier and admission tests pass; classification code has no filesystem, git, network, resolver, or runtime-state dependency.
- Runtime: table-drive orders-next promotion, active-order amendment, terminal replacement, control enqueue, edit, add-stage, leading recovery/scheduler-decision, leading quality/reflect, implementation-classified stage after a non-factory-looking prelude, repeated implementation/quality stages, repair/rework insertion, unknown keys, missing classes, and mismatched task/skill names.
- Prove factory-shaped unclassified input has one fail-closed behavior, ordinary `execute` orders remain ungated, invalid new input is rejected before admission, existing ambiguous canonical orders block dispatch/migration completion as `factory_unclassified`, and compact scheduler output never relies on an unsupported top-level class field.
