---
name: merge-pr
description: Merge a factory-order GitHub pull request after an accepted quality review. Refuses failing checks, never uses administrator bypass, and confirms the merged timestamp before succeeding. Use as the stage after quality on factory-issue orders.
schedule: "Follow-up stage after an accepted quality review on factory-issue orders. Merges the draft PR in the target repository; the loop then completes the order and the backlog adapter closes the issue and archives the Project item."
---

# Merge PR

Merge the GitHub pull request for a factory order that has passed the quality gate. Operate fully autonomously. Never ask the user.

## Input Contract

The stage prompt must include the order ID, the target repository URL, and the issue URL and number. This stage runs only in a `factory-issue` pipeline after an accepted quality stage; the quality verdict travels in the pipeline, not in a file. There is no tracked delivery record; `factory/` is not in Git.

## Find the PR

Locate the pull request in GitHub, not in files:

```bash
gh pr list -R <owner>/<repo> --head noodle/<order-id> --state all --json url,number,state,mergedAt,closingIssuesReferences,headRefName
```

Keep only PRs whose `closingIssuesReferences` contains the issue number. The issue's timeline (`gh api repos/<owner>/<repo>/issues/<issue-number>/timeline`) is an equivalent source; filter its cross-referenced PRs to head branch `noodle/<order-id>` the same way.

Exactly one PR may match. Zero matches means the delivery failed or the PR is not linked to the issue. Multiple matches means the branch/link contract was broken. Either way, stop and reject.

## Preconditions

Stop and reject (blocking `stage_message`) when any of these fail:

- The PR lookup above returns zero or multiple matches.
- `gh pr view <PR URL>` reports the PR is already closed without merging.
- `gh pr checks <PR URL>` reports any failing check. Pending checks are not failures; see below.

An already-merged PR is not a failure: confirm the merged timestamp and finish as success without re-merging.

## Merge

1. If the PR is still a draft, mark it ready with `gh pr ready <PR URL>`.
2. Inspect `gh pr checks <PR URL>`:
   - Failing checks → reject. Do not merge.
   - Pending checks → enable auto-merge with `gh pr merge --auto --merge <PR URL>` and poll `gh pr view <PR URL> --json state,mergedAt` for up to 15 minutes. If the PR has not merged when the window expires, emit a blocking `stage_message` and `stage_yield` describing the pending state. Do not mark anything done.
   - Green (or the repository has no checks) → merge with `gh pr merge --merge <PR URL>`.
3. Never pass `--admin` or any other flag that bypasses branch protections or required reviews.
4. Success requires proof: `gh pr view <PR URL> --json state,mergedAt` must report `state: MERGED` and a non-empty `mergedAt` timestamp. Anything else is a failure.

## Report

Report the result in the stage message and yield payload: the PR URL, check summary, merge method, and the confirmed `mergedAt` timestamp (or the failure reason). Do not write or commit any file in the outer factory worktree.

Do not close the GitHub issue and do not touch the Project item. The backlog adapter closes the issue and archives the item only after this stage and the order complete.

Then emit:

```bash
noodle event emit --session $NOODLE_SESSION_ID stage_yield --payload '{"message": "PR merged: <mergedAt>"}'
```

## Principles

- [[prove-it-works]]
- [[make-operations-idempotent]]
