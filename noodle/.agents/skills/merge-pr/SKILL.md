---
name: merge-pr
description: Merge a factory-order GitHub pull request after an accepted quality review. Refuses failing checks, never uses administrator bypass, and confirms the merged timestamp before succeeding. Use as the stage after quality on factory-issue orders.
schedule: "Follow-up stage after an accepted quality review on factory-issue orders. Merges the draft PR in the target repository; the loop then completes the order and the backlog adapter closes the issue and archives the Project item."
---

# Merge PR

Merge the GitHub pull request for a factory order that has passed the quality gate. Operate fully autonomously. Never ask the user.

## Input Contract

The stage prompt must include the order ID and the path to `factory/deliveries/<order-id>.md`. The delivery record is the source of truth for the issue URL, target repository, branch, and draft PR URL.

## Preconditions

Stop and reject (blocking `stage_message`) when any of these fail:

- The delivery record is missing or has `Status: blocked`.
- The delivery record has no `## Quality Review` section, or the latest verdict is not an accept.
- The draft PR URL is missing, or `gh pr view <PR URL>` reports the PR is already closed without merging.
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

Append a `## Merge` section to `factory/deliveries/<order-id>.md` with the PR URL, check summary, merge method, and the confirmed `mergedAt` timestamp (or the failure reason). Commit only that file in the outer factory worktree.

Do not close the GitHub issue and do not touch the Project item. The backlog adapter closes the issue and archives the item only after this stage and the order complete.

Then emit:

```bash
noodle event emit --session $NOODLE_SESSION_ID stage_yield --payload '{"message": "PR merged: <mergedAt>"}'
```

## Principles

- [[prove-it-works]]
- [[make-operations-idempotent]]
