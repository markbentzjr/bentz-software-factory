# Adversarial review: infrastructure recovery preservation branches

## Intent

Preserve completed cook implementation after dirty-root merge refusal, merge command failures, conflicts, cancellation, and scheduler restarts; reconcile GitHub Project backlog items with upstream issue state without resurrecting closed issues or reusing unsafe cache data. The review surface is draft PR #7 (`recovery/infra-preserve-unmerged-cook-branches`, tip `a83040e`) and draft PR #8 (`recovery/infra-github-backlog-stale-closed-issues`, tip `b632c32`). This review does not reimplement or merge either branch.

## Verdict: REJECT

Both preserved branches contain useful work and pass their committed focused tests, but each has a directly reproduced high-severity defect in the central recovery contract. The branches should remain draft until the high findings are fixed and covered by regression tests that model production behavior.

Cross-model reviewer note: the adversarial-review skill requires reviewers to run through the opposite model CLI (`codex exec` or `claude -p`). Neither `codex` nor `claude` is installed or on PATH in this environment, so no external reviewer output files could be produced. I did not substitute same-model subagents. The findings below are from direct Skeptic/Architect/Minimalist-style inspection plus executable probes.

## Findings

1. **high — PR #7: uncommitted cook work can still be silently destroyed after a successful rebase when stash restoration conflicts.**
   - Lens: Skeptic
   - Principle: prove-it-works, fix-root-causes
   - References: `noodle/worktree/commands_merge.go` lines 56-91 on the branch. The merge flow stashes dirty cook work, rebases, then ignores `stash pop` failure at lines 79-81, merges the committed branch at lines 83-89, and removes the worktree at line 91.
   - Concrete failure: main and the cook's uncommitted edit touch the same file, while the cook's committed work is disjoint. The rebase succeeds, but restoring the stash conflicts. Because the pop error is discarded, the merge is reported successful and the conflicted/dirty worktree is removed. The uncommitted edit is not part of the merge.
   - Executable probe: a temporary test in the preserved worktree copy failed with `merge succeeded despite stash-pop conflict; worktreeExists=false`. This is not a mock-only concern; it used real git worktrees.
   - Recommendation: before any root merge, verify that all stashed cook work was restored cleanly. Treat restore failure as a merge failure, leave the worktree intact, record the stash/conflict state or an independent checkpoint, and add a real-git regression test for successful-rebase-plus-pop-conflict. A safer structural fix is to checkpoint dirty cook state before rebase rather than depending on stash semantics.

2. **high — PR #8: GitHub issue-state decoding does not match the real GraphQL response shape, so production upstream reconciliation drops every project issue.**
   - Lens: Skeptic
   - Principle: prove-it-works, boundary-discipline
   - References: `noodle/adapters/github_repository_issues.go` lines 262-290; the fake response generator in `noodle/adapters/github_projects_test.go` reproduces the same incorrect shape.
   - Concrete failure: the query nests aliases under `repository`, and real `gh api graphql` returns `{"data":{"repository":{"issue0":...}}}`. The production code looks up `response.Data["issue0"]` and then expects a nested `issue` object. Neither matches. A temporary unit test using the real response shape produced `states=map[]` plus an unavailable-state warning.
   - Production impact: every upstream state is unavailable, every project issue is omitted, warnings prevent cache writes, and cache fallback also reconciles to empty. The stale-closed fix therefore removes open work as well as closed work.
   - Recommendation: decode `data.repository.<alias>` as the issue object itself, add a regression fixture byte-for-byte shaped like real `gh api graphql` output, and stop modeling the fake transport after the implementation's incorrect assumptions.

3. **high — PR #7: restart recovery loses remote-branch identity for interrupted cloud/remote cooks.**
   - Lens: Architect
   - Principle: boundary-discipline, foundational-thinking
   - References: `noodle/loop/reconcile.go` lines 243-256 constructs a recovery cook without a session; `noodle/loop/cook_merge.go` lines 51-60 can discover remote sync state only from `cook.session.ID()`; `noodle/loop/worktree_preservation.go` lines 20-37 depends on that merge-mode resolution.
   - Concrete failure: after a restart, `latestSessionID(stage)` is available but is not attached to the synthetic cook. `resolveMergeMode` reads an empty session ID and cannot open `spawn.json`, so preservation metadata omits `RemoteBranch`/`RemoteHead`. For Devin Cloud or similar runtimes whose final commits exist only on the pushed branch, the recovery prompt points at the local worktree/branch and re-orphans the authoritative remote work.
   - Recommendation: persist sync branch/head in canonical attempt metadata at dispatch/completion, or reconstruct a session handle from `latestSessionID(stage)` before calling `prepareCancellationPreservation`. Add a restart regression test with a `spawn.json` containing `SyncResultTypeBranch`.

4. **medium — PR #7: preservation metadata writes are best-effort while later retries still hard-reset dirty worktrees when metadata is absent.**
   - Lens: Skeptic
   - Principle: encode-lessons-in-structure, serialize-shared-state-mutations
   - References: `noodle/loop/worktree_preservation.go` lines 125-155 logs and returns on metadata persistence failures; `noodle/loop/schedule_recovery.go` lines 275-278 swallows write errors; `noodle/loop/cook_spawn.go` lines 92-96 resets existing dirty worktrees whenever durable preservation metadata is missing.
   - Concrete failure: a disk-full, canonical-state, or projection-write failure during cancellation leaves the worktree on disk but omits the metadata that tells retry not to reset it. A later retry can run `git checkout .` and `git clean -fd`, destroying the very uncommitted work cancellation preservation was meant to save.
   - Recommendation: make metadata persistence part of the cancellation transaction and fail closed/park recovery if it cannot be written. Independently, never reset a dirty existing worktree without an explicit preservation-or-discard decision.

5. **medium — PR #8: partial GraphQL failures have batch-wide blast radius in production.**
   - Lens: Skeptic
   - Principle: boundary-discipline, fix-root-causes
   - References: `noodle/adapters/github_projects.go` lines 48-57 and `noodle/adapters/github_repository_issues.go` lines 248-290.
   - Concrete failure: real `gh api graphql` exits non-zero when the GraphQL response contains an `errors` array, even when `data` is partially present. `githubCLIExec.Run` discards output and returns only an error. The partial-error handling inside `lookupGitHubIssueStates` is therefore mostly dead for the production transport. One deleted or inaccessible issue can cause every healthy issue in that batch of up to 50 to be treated as unavailable.
   - Recommendation: verify actual `gh api graphql` exit semantics in tests, preserve combined output for GraphQL partial-data responses, or query in a shape that avoids partial-object failure poisoning healthy aliases. Cover one bad issue among many valid issues in the same batch.

6. **medium — PR #8: the malformed-reference correction is incomplete; numbered issue-backed items with a missing content type still bypass upstream reconciliation.**
   - Lens: Skeptic
   - Principle: boundary-discipline
   - References: `noodle/adapters/github_repository_issues.go` lines 168-195.
   - Concrete failure: the fail-closed branch only runs when `content.type` equals `Issue`. A malformed item with a positive issue number, repository, and `/issues/` URL but no content type falls through and is emitted as actionable open backlog without any upstream state lookup. A temporary regression probe reproduced this and emitted `status: open` for the malformed item.
   - Recommendation: treat any numbered issue-backed project item as requiring a valid type, repository, number, and upstream state; otherwise skip it with a warning. Extend the regression tests beyond missing repository and zero issue number, and assert that warnings are emitted.

7. **medium — PR #8: cache fallback can report success with an empty backlog exactly during a GitHub outage.**
   - Lens: Architect
   - Principle: outcome-oriented-execution, prove-it-works
   - References: `noodle/adapters/github_repository_issues.go` lines 76-86 and 318-372.
   - Concrete failure: project-list failure triggers cache fallback, but fallback immediately performs upstream state lookups. If the same outage prevents those lookups, every cached issue line is dropped as unknown and the adapter exits successfully with empty output. Downstream warnings are advisory, so scheduling can continue with an empty backlog rather than treating sync as degraded.
   - Recommendation: when cached issue state cannot be confirmed at all, return a sync error or an explicit degraded result instead of successful empty output. If partial states are available, make the emitted subset and warnings explicit in tests.

8. **medium — PR #7: secret redaction misses common token key spellings.**
   - Lens: Skeptic
   - Principle: boundary-discipline
   - References: `noodle/worktree/merge_failure.go` lines 66-74.
   - Concrete failure: the word-boundary regex does not redact `access_token=...`, `github_token=...`, or `client_secret=...` because underscore is a word character. A temporary probe showed `access_token=abc123` surviving unchanged. These diagnostics are forwarded into scheduler reasons and durable state.
   - Recommendation: redact suffixes and common provider-specific keys (`access_token`, `refresh_token`, `github_token`, `client_secret`, bearer values), and add negative tests for each spelling. Prefer structured redaction over line-regex assumptions.

9. **low — PR #8: cache freshness behavior is internally inconsistent and batching boundaries are unproved.**
   - Lens: Minimalist
   - Principle: cost-aware-delegation, subtract-before-you-add
   - References: `noodle/adapters/github_repository_issues.go` lines 76-100; `noodle/adapters/github_projects.go` lines 201-240.
   - Details: successful runs write a cache that is never used as a positive cache; it is read only after project-list failure. If that is intentional freshness policy, rename/document it as an offline fallback rather than a sync cache. If not intentional, restore a safe fresh-cache path after reconciling upstream state. There are also no regression tests for 0/1/50/51-item batch boundaries or duplicate issue references, although the batching loop itself is simple.

10. **low — PR #7: the dirty-root safety claim is true only within a narrow tracked-file scope and is not directly asserted end to end.**
    - Lens: Skeptic
    - Principle: prove-it-works
    - References: `noodle/worktree/app.go` lines 166-181; `noodle/worktree/worktree_test.go` dirty-root coverage.
    - Details: the guard runs before rebase/stash/merge and I found no path in the reviewed merge-failure code that modifies pre-existing tracked dirty root files. However the guard deliberately ignores untracked files (`--untracked-files=no`), and the integration test does not read back the user's dirty file content after the refusal. The claim should be stated as “pre-existing tracked root modifications are not touched”; add a direct content assertion and document the untracked-file scope.

## What Went Well

- PR #7 adds real-git coverage for dirty-root refusal, command failure diagnostics, rebase-conflict classification, cancellation checkpoints, restart reconstruction, and retry reuse. Relevant `go test ./loop ./worktree -count=1` and `go vet ./loop ./worktree` passed on tip `a83040e` in an isolated copy.
- The dirty-root guard is evaluated before local or remote merge mutation, and failure paths no longer call the ordinary cleanup path in the exercised tests.
- PR #8 has the right safety direction for explicit malformed `Issue` items, bounded cache fallback age, output-dependent cache fingerprints, and per-repository grouping. Relevant `go test ./adapters -count=1` and `go vet ./adapters` passed on tip `b632c32` in an isolated copy.

## Lead Judgment

1. Accept. Reproduced with real git behavior; this directly violates the preservation intent.
2. Accept. Reproduced against the real GraphQL response shape; the committed fake encodes the implementation bug.
3. Accept. The code path structurally discards the session key needed to recover remote work.
4. Accept. Rare, but catastrophic for uncommitted work and caused by swallowed boundary failures.
5. Accept. Real `gh` exit behavior makes partial-result handling ineffective; batch blast radius should be explicit.
6. Accept. Reproduced with a malformed numbered issue item; the earlier medium finding is only partially fixed.
7. Accept. A successful empty result is the wrong boundary contract when no cached issue states can be confirmed.
8. Accept. Confirmed by probe; security redaction should err on over-redaction.
9. Accept as a design/test concern, not a blocker by itself.
10. Accept as a scoped verification gap, not evidence that dirty tracked files are currently modified.

Reviewer-output failure is accepted as an environmental limitation, not silently omitted: no cross-model CLI verdict exists for this round. The direct executable evidence is sufficient to keep both draft PRs unmerged.
