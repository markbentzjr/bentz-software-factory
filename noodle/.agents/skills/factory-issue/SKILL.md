---
name: factory-issue
description: Implement a GitHub issue backlog item in its target repository and deliver a draft pull request without merging. Use when the prompt includes a target repository URL and issue URL.
schedule: "Primary stage for GitHub issue backlog items with repository_url and issue_url. Follow with quality and reflect. Do not use ordinary execute for these external-repository items."
---

# Factory Issue

Implement one cross-repository GitHub issue item end to end. Operate autonomously. Never ask the user, never merge the pull request, never close the issue manually, and never bypass endpoint protection or repository protections.

## Input Contract

The stage prompt is the source of truth and must include:

- order ID
- target repository URL
- issue URL and number
- Factory Stage
- issue title
- full issue body, including acceptance criteria

Do not look for the item in `brain/todos.md`; the GitHub issue is the backlog source. If required input is missing or contradictory, record the blocker instead of guessing.

## Reconcile a Legacy Orphan First

When the prompt carries `needs_reconciliation: true` (the Project board says Done but the issue is still open), a previous runtime may have already delivered this work. Before implementing anything, find the PR that delivered it:

```bash
gh pr list -R <owner>/<repo> --head noodle/<order-id> --state all --json url,number,state,mergedAt,closingIssuesReferences,headRefName
```

Keep only PRs whose `closingIssuesReferences` contains the issue number. The issue timeline (`gh api repos/<owner>/<repo>/issues/<issue-number>/timeline`) is an equivalent source; filter its cross-referenced PRs to head branch `noodle/<order-id>` the same way.

- Exactly one open or merged PR exists: do not reimplement and do not create another PR. Report that PR in the yield message as the delivery so the `quality` and `merge-pr` stages can verify and merge it. An already-merged PR needs only the confirmation; `merge-pr` treats a confirmed `mergedAt` as success.
- No matching PR exists: the board status was wrong. Proceed with normal implementation below.
- Multiple matches, or the only match is a closed-unmerged PR: stop and report the state with the PR URLs, states, and `mergedAt` values as evidence. Do not guess, do not close the issue, and do not touch the Project item.

Never mark the Project item done or close the issue here. Completion happens only after `merge-pr` confirms the merge.

## Workspace

You start in the root of an isolated factory worktree. Do not create another Noodle worktree.

1. Resolve the primary factory checkout as `../..` from the current worktree root. Clone the target repository into `<primary factory checkout>/factory-repos/<owner>-<repo>`. If the clone already exists, verify it is a git repository rooted at that path (`git -C <path> rev-parse --show-toplevel`) before fetching/syncing it; a plain directory can make Git commands resolve to the outer factory repo. Re-clone or replace invalid scratch directories instead of trusting them. If another active order is using that clone, use an order-specific sibling directory instead and record why in the PR body.
2. Determine the target repository's default branch.
3. Create or reuse branch `noodle/<order-id>` from the default branch. Never force-push. For rework, prefer adding commits to the same branch and draft PR.
4. When the issue depends on another unmerged `noodle/` branch in the same target repository (for example, the default branch lacks an earlier delivery's code), base `noodle/<order-id>` on that sibling branch instead of the default branch. Record the base branch and required merge order in the PR body so reviewers sequence the stack correctly.
5. Read the target repository's own instructions (`AGENTS.md`, `CLAUDE.md`, README, contributing docs, project skills, and relevant specs/plans) before editing.

`factory-repos/` is primary-checkout scratch space and is already ignored by Git. Do not commit the clone into the factory repository. Never clone target repositories inside `.worktrees/`; the extra nesting can push target toolchains over the Windows legacy path-length limit and make otherwise valid builds or GUI tests fail.

## Implement

- Treat the issue body and acceptance criteria as the scope boundary.
- Follow the target repository's conventions, verification commands, and security constraints.
- Make the smallest complete implementation. Do not work on unrelated issues.
- Treat branch reuse as convergence: if the existing branch/PR already satisfies acceptance, refresh verification and record that no additional target-repository commits were needed rather than manufacturing churn.
- When required baseline code or design docs exist only outside the target default branch, prefer landing them through a prerequisite branch/PR. If the order must proceed, isolate the reconstructed baseline in dedicated commit(s) and record the source, exclusions, and residual review risk in the PR body; do not hide it inside the feature diff.
- Prefer test-driven changes when the target repository has test infrastructure.
- Run the strongest relevant verification available in the target repository and record exact commands and results.
- Make evidence reviewable: prefer committed tests/fixtures, CI run links, or saved artifacts for acceptance-critical claims. Local temporary scripts or caches may supplement that evidence, but cannot be the sole proof for externally sourced semantics.
- For externally sourced scope/restriction corrections, gather claim-by-claim provenance: exact authoritative URL(s), access or verification date, scoped object (agency operations, public portal/database, or pack artifact), and what each source establishes.
- Commit implementation changes only in the target clone, using the target repository's commit conventions.

## Deliver as a Draft PR

After verification:

1. Push `noodle/<order-id>` to the target repository origin. Do not force-push.
2. Reuse an existing open draft PR for that branch when present. Otherwise create a draft PR in the target repository.
3. The PR body must open with `Closes #<issue-number>` so GitHub links the PR to the issue. Later stages rediscover the PR through that link and the `noodle/<order-id>` head branch. The body must also summarize the implementation, list verification commands/results, include claim-by-claim provenance for externally sourced scope/restriction corrections, explain intentional broad generated-output diffs, and call out remaining risks or human-only steps.
4. Never merge the PR, enable auto-merge, close the issue, or mark the Project item done. A later `merge-pr` stage merges the PR after an accepted quality review, and Noodle writes the Project completion state after the order finishes.

## Reporting

The draft PR is the handoff. Do not create or commit any file in the outer factory worktree; `factory/` is not tracked by Git. Later stages rediscover the PR from the issue's linked-PR references, filtered to the `noodle/<order-id>` head branch, so keep all durable evidence in the PR body rather than in a factory file or an ephemeral transcript.

When externally sourced scope/restriction semantics are acceptance-critical, the PR body must map each claim to its authoritative URL(s), access/verification date or durable capture, scoped object, and what the source establishes.

If delivery is blocked, do not claim success. Describe the blocker, the exact evidence, and the next useful action in the yield message.

## Yield

Emit:

```bash
noodle event emit --session $NOODLE_SESSION_ID stage_yield --payload '{"message": "Factory issue delivered: <draft PR or blocker>"}'
```
