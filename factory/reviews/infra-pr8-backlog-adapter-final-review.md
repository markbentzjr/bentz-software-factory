# Final adversarial review: PR #8 stale closed-issue backlog adapter fix

- PR: https://github.com/markbentzjr/bentz-software-factory/pull/8
- Branch: `recovery/infra-github-backlog-stale-closed-issues`
- Reviewed tip: `9b59ea6d96f20c0bbf3475b5e347ea78f69b682d` (matched the claimed tip)
- Review mode: non-merging, review-only
- Date: 2027-01-01

## Intent

Restore the GitHub Project backlog adapter so issue-backed Project items are reconciled with real upstream GitHub issue state: upstream-closed issues (specifically Kyron #13-#21) must not reappear as actionable backlog, genuinely open upstream issues must remain actionable, partial GitHub/CLI failures must not have batch-wide blast radius, malformed references must fail closed, and cache fallback must never turn an outage into authoritative empty or unverified backlog state.

## Verdict: CONTESTED

The root stale-closed-issue defect is credibly fixed and independently reproduced as fixed against live GitHub data, but one previously reported outage mode is still directly reproducible: when the Project item list succeeds and the upstream issue-state lookup fails, the primary sync path still returns success with an empty backlog. That output is indistinguishable from a legitimately empty backlog and can be consumed as authoritative state.

## Cross-model reviewer execution constraint

The adversarial-review skill requires reviewers to run through the opposite model's CLI. Both required CLI paths were unavailable in this environment:

```text
codex_exit=127 (/usr/bin/bash: codex: command not found)
claude_exit=127 (/usr/bin/bash: claude: command not found)
reviewer_cli=unavailable
```

`/tmp/adversarial-review.KW9D12/skeptic.md` was missing and `/tmp/adversarial-review.KW9D12/architect.md` was only an empty shell-created redirection target. No subagent or same-model internal delegation was substituted, per the skill's hard constraint. The findings below are therefore the lead reviewer's independent adversarial assessment using the Skeptic, Architect, and Minimalist lenses, not a completed cross-model panel. This is a methodology limitation, not a code finding.

## Evidence actually run

| Check | Result |
|---|---|
| `git fetch origin pull/8/head:pr8-review` | fetched exact PR head |
| `git rev-parse HEAD` at detached PR checkout | `9b59ea6d96f20c0bbf3475b5e347ea78f69b682d` |
| `git diff --check origin/main...pr8-review` | pass, exit 0 |
| `go test ./adapters -count=1` from `noodle/` | pass, `ok github.com/poteto/noodle/adapters` |
| `go vet ./adapters` from `noodle/` | pass, exit 0 |
| Live `gh api graphql` for Kyron #13-#21 | exit 0; response shape was `data.repository.issue<N>.state`; all nine states were `CLOSED` |
| Live read-only Project probe through adapter functions | pass: `project_items=12 kyron_issue_backed_before=9 kyron_after=0 warnings=0` |
| Temporary primary-outage probe | reproduced defect: state lookup failure produced `err=<nil> output=""` |
| `go test ./... -count=1` from `noodle/` | not a clean full-suite signal: adapters and many packages passed, but root package failed because `ui/dist/client` is absent and `startup` failed because `vite`/`node_modules` are not installed |

No implementation files were modified. The two probe test files were temporary, deleted immediately after execution, and are not part of the commit.

## Prior findings re-checked against implementation

### 1. GraphQL aliases decoded from the wrong response shape — fixed

`lookupGitHubIssueStates` now decodes aliases under `data.repository` (`noodle/adapters/github_repository_issues.go:272-306` in the PR tree). This matches the independently captured live response for Kyron #13-#21:

```json
{"data":{"repository":{"issue0":{"state":"CLOSED"},"issue1":{"state":"CLOSED"},"issue2":{"state":"CLOSED"},"issue3":{"state":"CLOSED"},"issue4":{"state":"CLOSED"},"issue5":{"state":"CLOSED"},"issue6":{"state":"CLOSED"},"issue7":{"state":"CLOSED"},"issue8":{"state":"CLOSED"}}}}
```

### 2. Nonzero `gh` exits discarded partial stdout — fixed

`githubCLIExec.Run` now separates stdout and stderr and returns stdout bytes even when the process exits nonzero (`noodle/adapters/github_projects.go:49-65`). `lookupGitHubIssueStates` continues parsing nonempty stdout before deciding how much of the batch is usable (`github_repository_issues.go:262-306`). The focused partial-data fixture covers one valid alias plus one missing alias.

### 3. Numbered issue-backed items with missing `content.type` could bypass reconciliation — fixed for actionability

`projectItemIsIssueBacked` recognizes suspicious numbered issue-shaped items (`github_repository_issues.go:394-405`), while `projectItemRepositoryIssueID` fails closed unless type, number, and repository are valid (`github_repository_issues.go:408-423`). The second pass then skips invalid items with a warning (`github_repository_issues.go:179-183`). Existing regression coverage includes missing type, missing repository, and invalid issue number.

### 4. Project-list plus upstream-state outage could emit an empty backlog successfully — not fixed on the primary path

The cache fallback path now fails when no cached issue state can be confirmed (`github_repository_issues.go:388-390`), but that guard does not exist in the primary path. In the primary path, all unconfirmed upstream states are silently omitted (`github_repository_issues.go:188-190`), warnings are only printed to stderr (`github_repository_issues.go:92-93`), and the empty encoded output is written with a nil error (`github_repository_issues.go:95-106`).

Independent probe result:

```text
warning: skip project issues in markbentzjr/project-dashboard after upstream state lookup failed: fake gh failure: issue-state access failed for markbentzjr/project-dashboard
err=<nil> output=""
```

This preserves the exact failure semantics of the prior finding: a consumer cannot distinguish “GitHub outage” from “there are genuinely no actionable issues.”

### 5. Cache semantics and 0/1/50/51 batching boundaries were untested — substantially fixed

The cache is no longer a positive read cache: normal syncs fetch fresh Project data, fallback is age-bounded, and the fingerprint covers both scope and serialized output (`github_projects.go:208-247`). Focused tests cover no positive cache reuse, scope/config changes, output mutation, expiry, fixed maximum fallback age, total cache-confirmation failure, and removal of closed cached issues. `lookupGitHubIssueStates` batches in chunks of 50 (`github_repository_issues.go:254-256`), and tests cover 0, 1, 50, and 51 references.

## Findings

1. **[high] Primary upstream-state lookup failure is still reported as a successful authoritative empty or partial backlog.**
   - Evidence: unconfirmed states are dropped at `noodle/adapters/github_repository_issues.go:188-190`; warnings do not affect the return at `github_repository_issues.go:92-106`; temporary probe returned `err=<nil> output=""` during a total state lookup outage.
   - Lens: Skeptic (lead-applied; cross-model CLI unavailable)
   - Principle: fix-root-causes, prove-it-works, boundary-discipline
   - Recommendation: make upstream-state verification status explicit in the return contract. At minimum, if issue-backed references exist and zero states are confirmed, return an error instead of emitting output. Prefer also defining partial-outage semantics: either fail the sync or fall back to verified cache rather than emitting a partial projection as authoritative. Add a regression test for Project-list success plus total GraphQL outage.

2. **[medium] Issue-backed reference validation does not cross-check `content.url` against repository and number.**
   - Evidence: validation checks type, positive number, and repository at `noodle/adapters/github_repository_issues.go:408-423`, but the emitted `issue_url`/`url` are copied directly at `noodle/adapters/github_project_items.go:38-40` without verifying that the URL is the same issue. A malformed item naming `owner/a#2` but carrying `https://github.com/other/b/issues/99` can be state-verified against the first issue while sending downstream actors to the second URL.
   - Lens: Skeptic/Architect (lead-applied; cross-model CLI unavailable)
   - Principle: boundary-discipline
   - Recommendation: when `content.url` is present for an issue-backed item, parse it as a GitHub issue URL and require exact normalized owner, repo, and number equality; otherwise skip with a warning. Add a mismatch fixture.

3. **[low] Duplicate Project rows for the same issue are state-queried repeatedly.**
   - Evidence: references are appended without deduplication at `noodle/adapters/github_repository_issues.go:148-168`, so duplicate board rows can duplicate aliases and, across a boundary, unnecessary GraphQL batches.
   - Lens: Minimalist (lead-applied; cross-model CLI unavailable)
   - Principle: subtract-before-you-add, cost-aware-delegation
   - Recommendation: deduplicate state lookup references by canonical issue ID while retaining per-item reconciliation. This is optimization, not a blocker.

## What went well

- The production GraphQL shape is now correct, and the live Kyron probe confirms all nine upstream-closed issue-backed Project items are filtered out with zero adapter warnings.
- Genuinely open upstream issues remain actionable in the focused regression test (`TestSyncKeepsOpenUpstreamProjectIssueActionable`), so the fix is not simply dropping every issue-backed item.
- Partial stdout preservation is implemented at the correct boundary and prevents one missing issue alias from invalidating healthy aliases in the same batch.
- Cache behavior is conservative: no positive cache hits, bounded fallback age, scope/output fingerprinting, no cache write after warning-producing syncs, and no cached closed issue re-emission.

## Lead Judgment

1. **Accept** the high-severity primary-outage finding. It is directly reproduced, maps exactly to a prior finding, and should block integration despite the otherwise successful stale-closed-issue fix.
2. **Accept** the medium URL-consistency finding as a real boundary-validation gap, but not as a blocker for the specific Kyron stale-closed regression because production Project data normally generates repository, number, and URL from the same issue object.
3. **Accept** the low duplicate-query finding as an optional efficiency improvement only; it should not delay integration once the high finding is fixed.
4. **Reject any inference that the broader `go test ./...` failure is an adapter regression.** The observed failures are missing UI build artifacts/dependencies in this worktree, while the focused adapter suite and vet pass.

## Integration guidance

Do not integrate PR #8 as-is. Preserve the recovery chain and fix the primary-path outage contract first. After that, rerun the focused adapter suite plus a live read-only Project probe. The evidence already supports that the central stale-closed Kyron defect is fixed; the remaining blocker is outage semantics, not issue-state decoding.

