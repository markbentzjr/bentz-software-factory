# Post-fix adversarial review: PR #8 stale closed-issue backlog adapter

- PR: https://github.com/markbentzjr/bentz-software-factory/pull/8
- Branch: `recovery/infra-github-backlog-stale-closed-issues`
- Reviewed tip: `1e387ca22961b36d443745fcc4902bd80c56a89d`
- Prior reviewed tip: `9b59ea6d96f20c0bbf3475b5e347ea78f69b682d`
- Prior preserved review artifact: `recovery/infra-pr8-final-review-artifact` at `716c0b7f874ed2cdecc345d9a0be8f0d136e321d`
- Review mode: non-merging, review-only
- Date: 2027-01-01

## Intent

Restore the GitHub Project backlog adapter so issue-backed Project items are reconciled with real upstream GitHub issue state: upstream-closed Kyron issues #13-#21 must not reappear as actionable backlog, genuinely open upstream issues must remain actionable, malformed or inconsistent Project item references must fail closed, partial GitHub/CLI failures must not have batch-wide blast radius, cache fallback must be explicit and verified, and the primary path must never emit a successful authoritative empty backlog when Project listing succeeds but upstream state lookup fails.

## Verdict: PASS

The prior high-severity primary-path outage blocker is fixed and independently reproduced as fixed. I found no remaining high-severity defect. Two lower-severity correctness/robustness gaps remain: top-level/content repository mismatches are not fail-closed, and duplicate Project rows can still duplicate actionable output even though duplicate state queries were fixed.

This PASS is a limited-methodology verdict, not cross-model consensus.

## Cross-model reviewer execution constraint

The adversarial-review skill requires reviewers to run through the opposite model's CLI. Both required CLI paths were unavailable in this environment:

```text
codex_exit=127 (/usr/bin/bash: line 1: codex: command not found)
claude_exit=127 (/usr/bin/bash: line 1: claude: command not found)
reviewer_cli=unavailable
```

No subagent or same-model internal delegation was substituted, per the skill's hard constraint. The findings below are therefore the lead reviewer's independent adversarial assessment using the Skeptic, Architect, and Minimalist lenses, not a completed cross-model panel.

## Evidence actually run

| Check | Result |
|---|---|
| `gh pr view 8 --json headRefOid` | `1e387ca22961b36d443745fcc4902bd80c56a89d` |
| `git fetch` of PR branch and prior artifact branch | both fetched; prior artifact remained reachable at `716c0b7f874ed2cdecc345d9a0be8f0d136e321d` |
| `git diff --check origin/main...refs/remotes/origin/recovery/infra-github-backlog-stale-closed-issues` | pass, exit 0 |
| `go test ./adapters -count=1` from an archived pristine copy of the PR tree, `noodle/` | pass, `ok github.com/poteto/noodle/adapters` |
| `go vet ./adapters` from the same pristine copy | pass, exit 0 |
| pristine rerun after deleting temporary probes | `go test ./adapters -count=1 && go vet ./adapters`: pass |
| Live `gh api graphql` for Kyron #13-#21 | exit 0; all nine states `CLOSED` under `data.repository.issue<N>.state` |
| Live `gh api graphql` for project-dashboard #1-#3 | exit 0; all three states `CLOSED` |
| Live `gh project item-list 2 --owner markbentzjr --format json --limit 100` | exit 0; 12 items: 9 Kyron issue-backed rows plus 3 project-dashboard issue-backed rows |
| Live read-only `go run ./adapters github-projects-sync` | exit 0, zero stdout lines, empty stderr; legitimate empty output because all 12 currently listed upstream issues are closed |
| Live partial GraphQL probe through adapter code | pass: real nonzero `gh` exit for Kyron #13 plus nonexistent #99999 still preserved healthy alias `#13=CLOSED`, omitted missing alias, and emitted warnings |
| Temporary production-shaped fixture probe | pass: Kyron #13-#21 closed rows were filtered while an upstream-open project-dashboard row remained actionable |
| Temporary primary-outage probe | pass: Project-list success plus upstream state lookup failure returned an error and zero stdout bytes |
| Temporary negative probes | reproduced the two remaining findings below; probe files were temporary and removed before the pristine verification rerun |
| `go test ./... -count=1` from `noodle/` | not a clean full-suite signal: adapters and many packages passed, but root package failed because `ui/dist/client` is absent and `startup` failed because `vite`/`node_modules` are not installed |

No implementation files were modified. Temporary probe files existed only inside the throwaway archive copy and were deleted before rerunning pristine adapter verification.

## Production intent verification

### 1. Kyron #13-#21 must not reappear as actionable backlog — verified live

The live GraphQL response was:

```json
{"data":{"repository":{"issue0":{"state":"CLOSED"},"issue1":{"state":"CLOSED"},"issue2":{"state":"CLOSED"},"issue3":{"state":"CLOSED"},"issue4":{"state":"CLOSED"},"issue5":{"state":"CLOSED"},"issue6":{"state":"CLOSED"},"issue7":{"state":"CLOSED"},"issue8":{"state":"CLOSED"}}}}
```

The live Project currently contains exactly those nine Kyron issue-backed rows. The live adapter emitted zero rows because those nine plus project-dashboard #1-#3 are all upstream-closed. This is direct production evidence for the original defect being fixed.

### 2. Genuinely open upstream issues remain actionable — verified by fixture, not live

`TestSyncKeepsOpenUpstreamProjectIssueActionable` covers this, and my independent production-shaped probe also kept an open project-dashboard row while filtering all nine closed Kyron rows. There are currently no open issues in either live repository represented on the Project (`gh issue list --state open` returned `[]` for both), so a live open-issue proof was not possible without mutating GitHub state, which this review was forbidden to do.

### 3. Malformed Project item references fail closed — substantially verified, with one remaining gap

Existing and inspected coverage now rejects missing type, missing repository, invalid issue number, malformed URL, URL repository mismatch, and URL number mismatch. `projectItemRepositoryIssueID` validates type, positive number, repository, and exact canonical GitHub issue URL consistency at `noodle/adapters/github_repository_issues.go:449-505`.

The remaining gap is that the adapter never compares normalized top-level `item.Repository` with `item.Content.Repository` when both are present. `repositoryName` prefers content repository silently at `noodle/adapters/github_project_items.go:88-109`. See finding 1.

### 4. Partial GitHub/CLI failures do not corrupt whole batches — verified at lookup level; global fail-closed semantics are deliberate

A real live partial GraphQL response was independently captured:

```text
gh exit=1
stdout={"data":{"repository":{"issue0":{"state":"CLOSED"},"issue1":null}},"errors":[{"type":"NOT_FOUND",...}]}
stderr=gh: Could not resolve to an Issue with the number of 99999.
```

A temporary live probe passed that output through `lookupGitHubIssueStates` using `githubCLIExec{}`. The healthy `issue0` alias was still decoded as `CLOSED`; the missing alias remained unconfirmed. This directly confirms that the old stdout-discard/batch-wide aliasing defect is fixed at the lookup layer.

At the sync layer, any unconfirmed Project issue now makes the whole sync return an error rather than emitting a partially verified projection. That is intentionally stricter than partial availability and is documented in `noodle/adapters/README.md`. Given the current NDJSON contract has no explicit degraded/completeness marker, I accept that tradeoff as fail-closed rather than treating it as the old hidden batch-corruption defect.

### 5. Cache fallback is explicit and verified — verified for cached issue rows, with an empty-output limitation

Cache behavior is conservative: no positive read cache, use only after Project fetch failure, bounded fallback age, scope/output fingerprinting, no cache write after warning-producing syncs, revalidation of cached issue rows, and failure when any cached issue state cannot be confirmed. The focused cache tests pass.

One limitation remains: a successful empty backlog is never written to the cache because `writeGitHubProjectSyncCache` returns early for `output == ""` (`noodle/adapters/github_projects.go:235-238`), and `readGitHubProjectSyncCache` also rejects empty cached output (`github_projects.go:220-221`). See finding 3.

### 6. Primary-path outage blocker — fixed and independently reproduced as fixed

In the updated implementation, unconfirmed upstream states are accumulated at `noodle/adapters/github_repository_issues.go:199-205`; if any exist, the function returns a verification error at `github_repository_issues.go:251-257`. The caller returns that error before encoding or writing any output at `github_repository_issues.go:93-110`.

Independent probe result:

```text
=== RUN   TestReviewProbeUpstreamOutageCannotSucceedEmpty
warning: skip project issues in markbentzjr/project-dashboard after upstream state lookup failed: fake gh failure: issue-state access failed for markbentzjr/project-dashboard
--- PASS: TestReviewProbeUpstreamOutageCannotSucceedEmpty
```

This directly closes the prior high-severity blocker: the primary path cannot report success with authoritative empty or partially confirmed output after an upstream state lookup outage.

### 7. Prior medium URL-consistency finding — fixed

`validateProjectItemIssueURL` now requires HTTPS, exact `github.com` host, no userinfo/query/fragment, `/owner/repo/issues/N` shape, positive issue number, normalized repository equality, and issue-number equality (`noodle/adapters/github_repository_issues.go:472-505`). Existing negative fixtures cover repository mismatch, number mismatch, and malformed non-issue paths.

### 8. Prior low duplicate-query finding — fixed for state queries; output duplication remains

State references are deduplicated before batching at `noodle/adapters/github_repository_issues.go:152-177`, and `TestSyncDeduplicatesRepeatedProjectRowsForStateLookup` verifies one alias/query for duplicate rows. That specific prior finding is fixed.

However, duplicate Project rows for the same upstream issue still each append a backlog row with the same downstream ID because the emission loop writes before any duplicate check (`github_repository_issues.go:210-219`). See finding 2.

## Findings

1. **[medium] Top-level/content repository mismatches are not fail-closed.**
   - Evidence: `repositoryName` silently prefers `item.Content.Repository` over top-level `item.Repository` (`noodle/adapters/github_project_items.go:88-109`). `projectItemRepositoryIssueID` then validates only the resolved repository and `content.url` (`noodle/adapters/github_repository_issues.go:449-469`); it never compares both repository fields when both are present.
   - Probe result: a Project item with top-level repository `markbentzjr/project-dashboard`, content repository `other/repo`, and a mutually consistent content URL remained actionable as `gh-other-repo-2` with `verificationErr=<nil>` and no warnings.
   - Lens: Skeptic/Architect (lead-applied; cross-model CLI unavailable)
   - Principle: boundary-discipline
   - Recommendation: normalize both repository fields independently. If both are present and differ, skip the item with a warning before state lookup or emission. Also require the canonical URL to match that same normalized repository. Add a regression fixture for top-level/content mismatch.

2. **[low] Duplicate Project rows for one upstream issue can duplicate actionable output.**
   - Evidence: state lookup references are deduplicated (`noodle/adapters/github_repository_issues.go:168-176`), but the emission loop appends every open Project row before recording IDs (`github_repository_issues.go:210-219`). The duplicate checks at `github_repository_issues.go:237-245` only protect linked-repository additions, not Project rows themselves.
   - Probe result: two open rows for `markbentzjr/project-dashboard#2` emitted two actionable NDJSON objects, both with ID `gh-markbentzjr-project-dashboard-2`.
   - Lens: Minimalist/Skeptic (lead-applied; cross-model CLI unavailable)
   - Principle: subtract-before-you-add, serialize-shared-state-mutations
   - Recommendation: deduplicate issue-backed Project rows by canonical issue ID during emission, with deterministic precedence documented (for example first Project-row order or explicit Factory Stage priority). This is not a blocker for the outage fix, but it avoids duplicate scheduling/context noise.

3. **[low] Verified empty successful output cannot use cache fallback.**
   - Evidence: empty output is neither written (`noodle/adapters/github_projects.go:235-238`) nor accepted when read (`github_projects.go:220-221`). A temporary probe expecting a fingerprinted successful empty backlog to round-trip through the cache failed.
   - Lens: Skeptic (lead-applied; cross-model CLI unavailable)
   - Principle: prove-it-works
   - Recommendation: either document that empty backlogs intentionally have no offline fallback, or encode cache presence separately from output length so a verified empty projection can be used within the same bounded fallback rules. This is an availability limitation, not a correctness blocker.

4. **[low] The brain repository-scope note is now less precise than the adapter contract.**
   - Evidence: `noodle/brain/codebase/github-project-repository-scope.md` still says unverified issues are omitted and lookup failures are reported as warnings, but does not state the new critical invariant that any unconfirmed Project issue state fails the sync without stdout. `noodle/adapters/README.md` does state this correctly.
   - Lens: Architect (lead-applied; cross-model CLI unavailable)
   - Principle: encode-lessons-in-structure
   - Recommendation: update the brain note to mirror the README invariant so future recovery work does not reintroduce warning-only success semantics.

## What went well

- The primary outage blocker is fixed at the correct boundary: verification failure returns before encoding output, and the regression test asserts both nonzero error and zero stdout bytes.
- The production GraphQL shape is correct, and live partial nonzero `gh` output no longer discards healthy aliases.
- The stale-closed Kyron defect is proven against live production data, not only synthetic fixtures.
- Open upstream issues remain actionable in focused coverage; the implementation does not simply drop all issue-backed rows.
- URL consistency validation is strict and canonicalized.
- Cache fallback is explicit, age-bounded, fingerprinted, non-positive, and revalidated before cached issues are emitted.
- Linked repository feed failures remain isolated as warnings and do not discard healthy Project items or other feeds in the successful-sync path.

## Lead judgment

1. **Accept finding 1.** It is a real boundary-validation gap against the stated malformed/inconsistent metadata intent. I classify it medium rather than high because both fields are normally generated from the same GitHub issue object and the central outage blocker is fixed, but it should be corrected before treating metadata validation as complete.
2. **Accept finding 2 as low.** The prior duplicate-query finding is fixed; this is a narrower output duplication/robustness issue, not evidence that the outage fix failed.
3. **Accept finding 3 as low and optional.** Failing to cache empty output reduces availability during Project-list outages but never emits incorrect authoritative data. It may be a conscious conservative choice; if so, document it.
4. **Accept finding 4 as low.** The README is correct, but the durable brain note should encode the same invariant because future agents rely on it during recovery.
5. **Reject any inference that the broader `go test ./...` failure is an adapter regression.** The observed failures are missing UI build artifacts/dependencies in the review environment, while focused adapter tests and vet pass.
6. **Reject the claim that partial state lookup still corrupts healthy aliases.** The live probe proves healthy partial data survives. The deliberate whole-sync error for any unconfirmed Project issue is a fail-closed availability tradeoff imposed by the current success-only NDJSON contract, not hidden batch corruption.

## Integration guidance

The high-severity blocker that previously made PR #8 unintegrable is fixed. From this review's limited-methodology perspective, the remaining findings do not re-establish a high-severity outage or stale-closed-issue correctness defect. If the strict reading of “inconsistent metadata fail closed” includes denormalized top-level/content repository disagreement — and I believe it should — fix finding 1 before considering metadata validation complete. This review does not merge, approve merge, close, mark ready, or mutate any GitHub issue or Project item.
