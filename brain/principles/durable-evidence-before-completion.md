# Durable Evidence Before Completion

**Principle:** Never treat a factory stage as complete until the evidence required for that stage is committed in the canonical delivery record and validated there. Process exit, `stage_message`, transcripts, target-repository PR status, and review comments are inputs to evidence, not completion proof.

## Why

In the `gh-markbentzjr-kyron-17` cycle, the target work and PR #32 review evidence existed, but `factory/deliveries/gh-markbentzjr-kyron-17.md` was absent from the factory mainline at `d02fefa`. The missing artifact forced a later reconstruction in non-merging draft PR #10 (commits `b5b6311` and `000fbd7`) instead of letting reflection inspect a contemporaneous record. The recovery stayed correctly narrow: it labeled the record as recovered evidence and did not reimplement Kyron work, merge PR #32, mutate Play/issue state, or touch target implementation files.

## Rules

- Committed evidence precedes advancement. Implementation must commit its delivery record before implementation completion; quality must append its verdict and evidence to the same record before quality completion; reflect must treat absent or malformed records as orchestration failure, not as a cue to invent missing details.
- `stage_message` and transcripts are ephemeral control-plane context. They can explain a decision but cannot be the sole audit source.
- Recovery is narrow preservation. Recover only the missing artifact, label reconstruction and provenance, preserve exact remote refs/URLs/checksums, and do not merge evidence-only PRs or restart target-repository implementation.
- Pending review is not a license to discard or restart work. Preserve completed branches, review artifacts, and evidence records as narrow non-merging refs while the admitting PR or control decision is pending. Push the exact ref/commit remotely and index it on the draft PR or durable control artifact so the next stage resumes from that evidence instead of repeating review or rediscovering local worktrees. PR #9 used exact `recovery/order-1-pr9-plan-*` review-artifact commits this way while the plan stayed under adversarial review.
- A dirty primary checkout is a routing constraint, not a blocker. Use an isolated worktree, commit only owned evidence/brain files, and push the narrow branch immediately; never modify, stash, reset, or clean user-dirty root files. A local-only recovery branch is not durable: at 2027-01-01 inspection, the earlier Kyron reflection commit `407a3ef` existed only on local `recovery/gh-markbentzjr-kyron-17-reflect-20270101-080002` and no remote ref contained it.
- Recovered evidence must distinguish direct verification, reconstructed claims, and self-reported claims. Label missing worktrees/transcripts and ephemeral local outputs instead of upgrading them to direct proof.

## Structural enforcement

The factory delivery evidence gate plan in draft PR #9 (fifth revision `9f6a0b4733e6b1a83aa6aacf0972cf9b55959b10`, adversarial review PASS) is the correct structural route: versioned machine-readable delivery records, immutable stage/attempt identity, locator capture before decisions, an explicit `writer_exited` state, merge facts separate from completion authorization, the same fail-closed validation on normal/manual/pending-review/crash-recovery paths, machine-owned retry for resolver failures, and preservation of negative evidence through cleanup. Once implemented, absent, stale, malformed, or unavailable evidence blocks merge, completion, and backlog-done transitions instead of relying on future agents to remember this note.

See also [[principles/prove-it-works]], [[principles/encode-lessons-in-structure]], and [[principles/serialize-shared-state-mutations]].
