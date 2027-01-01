---
name: quality
description: Post-cook quality gate. Reviews completed cook work for correctness, scope discipline, and principle compliance. Emits stage_message events with findings. Triggers after execute stages, on '/quality', 'review this', 'check the work', 'assess quality'.
schedule: "Follow-up stage after execute or factory-issue. Use cross-provider review when multiple providers are configured; otherwise use the project routing default."
---

# Quality

Review completed cook work. Emit a `stage_message` event with your assessment. See `references/stage-message-schema.md` for the event schema.

Operate fully autonomously. Never ask the user.

## Step 0 -- Load Principles

Read `brain/principles.md` and follow every `[[wikilink]]`. These govern the review. Do NOT skip this.

## Assessment Pipeline

Run in order. Stop early and reject on any high-severity finding.

### Factory Issue Reviews

When the prompt carries a target repository URL, an issue URL, and an order ID (a `factory-issue` order), the review target is the linked cross-repository draft PR, not the factory repo's local diff. There is no tracked delivery file; `factory/` is not in Git.

- Find the draft PR from GitHub, not from files. List candidates with `gh pr list -R <owner>/<repo> --head noodle/<order-id> --state all --json url,number,state,closingIssuesReferences,headRefName` and keep only PRs whose `closingIssuesReferences` contains the issue number, or read the issue's cross-references (`gh api repos/<owner>/<repo>/issues/<issue-number>/timeline`) and filter to head branch `noodle/<order-id>`. Require exactly one match; zero or multiple matches is a blocking finding.
- Review the issue acceptance criteria against the draft PR using `gh pr view`, `gh pr diff`, and `gh pr checks`. Clone or fetch the target repository under the primary checkout's root-level `factory-repos/` only when inspection or verification requires it; do not clone target repositories inside `.worktrees/`. Verify any reused `factory-repos/` checkout is a git repository rooted at that path before trusting Git evidence; scratch directories without `.git` can resolve to the outer factory repo.
- Inspect check status as evidence. Classify each failing check as introduced, pre-existing, or unrelated with evidence (for example, compare recent default-branch runs); unclassified failing checks are blocking. Treat pending checks as unresolved evidence, not success. An empty check rollup is not a pass — record whether the repo has CI at all and treat absent CI as missing evidence, not green.
- Judge whether the verification evidence is strong enough for the target repository and durable enough for audit. Committed tests/fixtures, CI run links, or saved artifacts can carry proof; local temporary scripts or caches are supplemental only and cannot be the sole proof for externally sourced semantics. Do not require Noodle's Go checks unless factory orchestration code changed.
- For externally sourced scope/restriction corrections, require claim-by-claim provenance: exact authoritative URL(s), access/verification date or durable capture, scoped object, and what each source establishes. Treat bare "live page confirms" notes or regression tests alone as insufficient, and reconcile apparently conflicting source statements instead of cherry-picking.
- For registry or generated-output work, judge scope semantically. A narrow metadata correction can legitimately produce broad generated diffs when the pipeline starts rendering existing data uniformly; require the PR body to explain that mechanism and show unrelated source data did not change. Unexplained collateral data edits are scope violations.
- When a PR contains a disclosed reconstructed or ported baseline that is absent from the target default branch, verify it is isolated from the feature commit(s), that the PR body names the source and exclusions, and treat missing provenance as blocking scope risk. A disclosed baseline can be accepted with explicit maintainer-review risk when feature verification is strong.
- List other open draft PRs whose head branches start with `noodle/` in the same target repository. Compare file ownership and shared contracts with parallel sibling work; unresolved overlap or semantic conflict is blocking.
- When the PR declares a stacked base, verify it actually targets that base branch and that the recorded merge order is correct; a PR pointed at the wrong base would merge onto the wrong tree.
- Never merge the PR, close the issue, or update the GitHub Project item. An accepted verdict hands the PR to the `merge-pr` stage, which owns the merge.
- Reject when implementation or required verification is missing, when the agent claims success without a draft PR, or when the PR merges unrelated scope.
- Record the verdict in the `stage_message`, not in a tracked artifact. Include the verdict, evidence/provenance assessment, check classification, adjacent-PR assessment, and non-blocking concerns so the reflect stage and maintainer have a durable trail.

For ordinary local orders, continue with the standard pipeline below.

### 1. Scope Check

- Read the plan phase the cook was assigned (from the cook's initial prompt or mise context).
- Run `git diff --stat` and `git log --oneline` for the cook's commits.
- Flag files changed outside the plan phase's stated scope as scope violations.

### 2. Code Quality

- `go vet ./...` and `go test ./...` must pass.
- Run `sh scripts/lint-arch.sh` if it exists.
- Check error handling follows project conventions (failure-state messages, not expectation messages).

### 3. Principle Compliance

- For each changed file, check against loaded principles.
- Common violations: bolted-on changes instead of redesign (redesign-from-first-principles), missing verification (prove-it-works), unnecessarily added complexity (subtract-before-you-add).

### 4. Test Evidence

- New behavior must have new tests.
- Tests must assert outcomes, not implementation details.
- Check coverage of edge cases mentioned in the plan phase.

### 5. Runtime Verification

- If the plan phase specifies runtime checks, verify they were performed.
- "It compiles" is not verification.

## Verdict

Emit a `stage_message` event with your assessment:

```sh
noodle event emit --session $NOODLE_SESSION_ID stage_message --payload '<json>'
```

**Accept**: Emit with `blocking: false`. The pipeline continues and the scheduler sees the green light.

```json
{ "message": "All checks pass. Tests green, scope clean.", "blocking": false }
```

**Reject**: Emit with `blocking: true` (or omit `blocking`). The scheduler reads findings and decides (retry, add oops stage, or abort).

```json
{ "message": "Rejected: 3 high issues. [1] Missing test for edge case in handleCompletion. [2] Scope violation: modified cook_merge.go outside plan phase scope. [3] Error message uses expectation form.", "blocking": true }
```

Write the message as natural language the scheduler can act on. Include specific file paths, line context, and principle violations so the scheduler can brief the retry cook.

After emitting the assessment, emit `stage_yield` so a non-clean agent exit cannot discard a completed review:

```sh
noodle event emit --session $NOODLE_SESSION_ID stage_yield --payload '{"message": "Quality review complete: <accept or reject summary>"}'
```

## Non-blocking Issues

Issues that don't warrant rejection (style nits, minor improvements, documentation gaps): file as backlog items via the backlog adapter.

## Principles

- [[prove-it-works]]
- [[outcome-oriented-execution]]
