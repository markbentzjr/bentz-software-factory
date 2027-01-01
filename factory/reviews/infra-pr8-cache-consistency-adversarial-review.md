# Adversarial review: PR #8 cache-consistency follow-up

- PR: https://github.com/markbentzjr/bentz-software-factory/pull/8
- Branch reviewed: `recovery/infra-github-backlog-stale-closed-issues`
- Reviewed head: `dd0014e2993f68392675d0003feb67995db5c88b`
- Prior reviewed head: `b1844bcf4fbdec1ab09312043d1b9ef4020baa68`
- Head relationship: `b1844bcf4fbdec1ab09312043d1b9ef4020baa68` is an ancestor of `dd0014e2993f68392675d0003feb67995db5c88b` (`git merge-base --is-ancestor` exit 0); the new head is the fast-forward sequence `e06ec2f`, `f5871f8`, `38fa21a`, `d53d0fc`, `dd0014e`.
- Prior artifact read: `factory/reviews/infra-pr8-collision-cache-followups-adversarial-review.md` at `8fd435b633fe3dc0ada3e160c3902a40e9e4dff3` on `recovery/infra-pr8-collision-cache-followups-review-20270101`
- Evidence comment read: non-merging evidence update for `dd0014e2993f68392675d0003feb67995db5c88b` on PR #8, created 2027-01-01T15:54:58Z
- Review mode: non-merging, review-only
- Date: 2027-01-01

## Intent

Close the last PR #8 cache-consistency residuals without regressing the stale-closed-issue fix. Cached NDJSON must be a canonical projection schema: wrong or inconsistent issue URLs, noncanonical IDs, type/URL inconsistencies, issue-shaped rows mistyped as non-Issue, cached PullRequest rows, malformed non-Issue repository metadata, and lossy legacy draft IDs must invalidate fallback instead of producing empty or partial output; missing issue URLs must be repaired canonically and still revalidated upstream. Non-Issue Project item IDs must be lossless and deterministic. PullRequest rows must have explicit semantics. The preserved invariants are that closed upstream issues stay filtered, open upstream issues remain actionable, primary and cache upstream outages fail closed with zero stdout, partial nonzero GraphQL stdout does not corrupt healthy aliases, verified-empty output round-trips, duplicate precedence is deterministic, issue IDs are collision-resistant, missing primary URLs are canonically synthesized, inventory truncation is bounded, and live empty output is legitimate.

## Verdict: PASS

PASS, limited methodology: no high-severity defect was found, and the three residual areas are closed at the layer at which they were specified. This is not cross-model consensus because the required independent reviewer CLIs were unavailable.

The review independently reproduced two residual adjacent defects: one medium primary-path type/URL consistency gap and one low duplicate-precedence availability gap. Neither invalidates the verified production behavior on the current live board, and neither is a high-severity blocker under the adversarial-review severity gate. The medium finding should still be fixed before calling malformed type/URL hardening complete end to end.

## Cross-model reviewer execution constraint

The adversarial-review skill requires reviewers to run through the opposite model's CLI and prohibits same-model subagents as substitutes. I did not use subagents or internal delegation as reviewers. The execution environment did not make an independent opposite-model CLI available:

```text
review_dir=/tmp/adversarial-review.aChy4H
codex_exit=127 (/usr/bin/bash: line 1: codex: command not found)
claude_exit=127 (/usr/bin/bash: line 1: claude: command not found)
reviewer_cli=unavailable
architect.md existed only as a zero-byte shell redirection artifact; no skeptic.md existed
where.exe codex exit=1
where.exe claude exit=1
npx --no-install @openai/codex --version exit=1 (package missing; npm reported @openai/codex@0.180.0 not installed)
npx --no-install @anthropic-ai/claude-code --version exit=1 (package missing; npm reported @anthropic-ai/claude-code@2.1.358 not installed)
unity-ai MCP list_tools failed before any tool schema could be discovered
```

Lens labels below are lead-applied lenses, not independent reviewer outputs. No consensus is claimed.

## Evidence actually run

| Check | Result |
|---|---|
| `gh pr view 8 --json headRefOid` | `dd0014e2993f68392675d0003feb67995db5c88b`, draft/open, no newer head observed at review start |
| prior-head ancestry check | pass; `b1844bcf` is an ancestor of `dd0014e` |
| pristine extracted-head `go test ./adapters -count=1` | pass |
| pristine extracted-head `go vet ./adapters` | pass |
| `git diff --check origin/main...dd0014e` | pass |
| live `gh project item-list 2 --owner markbentzjr --format json --limit 1000` | exit 0; `totalCount=12`, `len(items)=12`, 12 issue-backed rows |
| live GraphQL Kyron #13-#21 | all `CLOSED` |
| live GraphQL project-dashboard #1-#3 | all `CLOSED` |
| live read-only adapter run with cache redirected to temporary path | exit 0, zero stdout bytes, zero stderr bytes |
| live cache after adapter run | `has_output=true`, `len(output)=0`, 64-hex-character fingerprint |
| live partial GraphQL probe: Kyron #13 plus nonexistent #99999 | `gh` exit 1; 235 stdout bytes contained `issue0.state=CLOSED` and `issue1=null`; stderr contained the not-found error |
| independent cache-consistency probe matrix | pass: wrong URL, mismatched URL fields, noncanonical ID, mistyped issue-shaped row, cached PullRequest row, malformed non-Issue repository metadata, lossy legacy non-Issue ID, and valid-plus-malformed cache all errored with zero stdout and zero GraphQL calls |
| independent missing-cache-URL probe | pass: missing `repository_url`, `issue_url`, and `url` were canonically repaired; exactly one upstream state revalidation call occurred |
| independent core-invariant probe suite | pass: closed/open filtering, primary outage zero stdout, cache outage zero stdout, partial nonzero GraphQL alias preservation, verified-empty cache round-trip |
| independent identity/duplicate/URL/inventory probe suite | pass: lossless non-Issue IDs, collision-resistant repository issue IDs, deterministic duplicate precedence across reversed input, canonical missing URL synthesis, 999-row success and 1000-row conservative failure |
| independent PullRequest semantics probe | pass: PullRequest row omitted, draft retained, zero state lookups |
| independent adversarial defect probes | two expected-failure probes reproduced findings 1 and 2 below |
| temporary probe isolation | probe files were confined to the temporary extracted copy; no implementation files in the repository worktree were changed |

The temporary probe file was not committed. Its material inputs and outputs are recorded in the findings so this artifact does not depend on the temporary file as sole evidence.

## Closure status for residual findings

1. **Canonical malformed-cache row consistency: CLOSED for cache-fallback boundary input.**
   Independent cache probes showed that wrong issue URLs, mismatched/noncanonical IDs, cached PullRequest rows, issue-shaped rows mistyped as `DraftIssue`, malformed JSON mixed with a valid row, malformed non-Issue repository metadata, and lossy legacy non-Issue IDs invalidate the entire cache fallback with zero stdout and zero GraphQL state lookups. A cached issue row missing URL metadata is not emitted as-is: fallback rewrites `repository_url`, `issue_url`, and `url` to the canonical `https://github.com/markbentzjr/project-dashboard/issues/2` form and still performs exactly one upstream state lookup before emission. The implementation validates issue rows as canonical identities at `noodle/adapters/github_repository_issues.go:571-642` and rejects non-Issue URL/type inconsistencies at `noodle/adapters/github_repository_issues.go:525-568` and `:645-684`.

2. **Lossless/deterministic non-Issue Project item IDs: CLOSED.**
   `githubProjectItemBacklogID` uses base64url encoding of the raw Project item ID at `noodle/adapters/github_project_items.go:95-111`. The independent probe confirmed that `PVTI_ABC-def` and `PVTI_abc_def` produce distinct IDs and that both IDs round-trip exactly to the original raw item IDs. This closes the underscore/hyphen/case collision residual.

3. **Explicit PullRequest row semantics: CLOSED.**
   PullRequest rows are explicitly outside backlog scope. They are classified before issue validation at `noodle/adapters/github_repository_issues.go:186-190` and `:696-705`, omitted from emission, and carry the documented warning `PullRequest project rows are out of scope`. The independent probe retained a normal draft row, omitted the PullRequest row, and made zero upstream issue-state calls. Cached PullRequest rows are noncanonical and invalidate cache fallback.

## Independent regression verification of preserved invariants

1. **Upstream closed/open filtering:** pass. In an independent synthetic two-issue probe, `owner/repo#2=CLOSED` was filtered while `owner/repo#3=OPEN` was the sole emitted item.
2. **Primary outage fail-closed with zero stdout:** pass. A total upstream state lookup failure for the only actionable Project issue returned an error and zero stdout bytes.
3. **Cache outage fail-closed with zero stdout:** pass. A valid cached issue plus Project-list failure plus state-lookup failure returned an error and zero stdout bytes.
4. **Partial nonzero GraphQL stdout handling:** pass. With production-shaped partial stdout and a nonzero CLI error, the healthy alias remained `OPEN`, the missing alias had no invented state, and warnings were preserved. The live `gh api graphql` probe confirmed the real CLI emits that partial stdout shape while exiting 1.
5. **Verified-empty cache round-trips:** pass. A legitimate empty Project produced `has_output=true` with empty output; after forcing Project-list failure, fallback succeeded with zero stdout and zero GraphQL calls.
6. **Deterministic duplicate precedence:** pass. Reversing the row order produced byte-identical output choosing the lexicographically smaller Project item ID/title fixture.
7. **Collision-resistant issue IDs:** pass. `owner/a_b`, `owner/a-b`, and `owner/a.b` produced distinct issue-backed IDs.
8. **Canonical missing-URL synthesis:** pass. A primary Project issue with normalized repository `owner/repo.name` and number 12 but no URL synthesized `https://github.com/owner/repo.name/issues/12` for both `issue_url` and `url`.
9. **Bounded inventory behavior:** pass. A synthetic 999-row inventory succeeded; 1000 rows failed closed as potentially truncated.
10. **Live adapter output legitimacy:** pass. The live board has 12 issue-backed rows, all upstream closed; the live adapter emitted zero stdout bytes and zero stderr bytes and wrote an explicit verified-empty cache entry. Open-issue behavior is therefore proven synthetically, not against a live open row, because the current live board has no open issue-backed rows.

## Findings

1. **[medium] Primary-path type/URL validation still lets a narrow issue-shaped non-Issue row through unverified.**
   - Evidence: `projectItemIsIssueBacked` returns false immediately when `content.number <= 0` (`noodle/adapters/github_repository_issues.go:707-719`), before considering an issue-shaped `content.url`. `githubProjectBacklogItem` then copies any nonempty `content.url` into both `issue_url` and `url` regardless of content type (`noodle/adapters/github_project_items.go:39-46`), and the row is emitted at `noodle/adapters/github_repository_issues.go:271-272`.
   - Independent probe input: a Project row with `id=PVTI_shape`, `content.type=DraftIssue`, no content number, and `content.url=https://github.com/owner/repo/issues/7`.
   - Independent probe output: the row was emitted with `id=gh-project-item-UFZUSV9zaGFwZQ`, `content_type=DraftIssue`, `issue_url=https://github.com/owner/repo/issues/7`, `url=https://github.com/owner/repo/issues/7`, and **zero warnings**. No upstream state verification occurred because the row was treated as non-Issue.
   - Why it matters: this is the same type/URL confusion class the cache schema now rejects. In fact, once serialized, the cache validator would reject this exact shape because a non-Issue row has `issue_url`/`url` (`github_repository_issues.go:663-668`). The primary boundary is therefore looser than the cache projection it writes. A malformed Project row can present an issue URL as actionable work without verifying whether that issue is closed. The trigger is narrow because real GitHub issue rows normally have canonical type and positive numbers, so this is medium rather than high.
   - Lens: Skeptic (lead-applied)
   - Principle: boundary-discipline, prove-it-works, fix-root-causes
   - Recommendation: at the Project boundary, treat any non-Issue row carrying an issue-shaped URL as malformed and skip it with a warning regardless of whether `content.number` is present, or parse the URL enough to classify and state-verify it as an issue. Add a regression probe for `DraftIssue` plus `/issues/` URL with no `content.number`, and keep primary output and cache projection schemas consistent.

2. **[low] A duplicate row with a missing Project item ID can suppress a valid duplicate for the same open issue.**
   - Evidence: rows with empty `item.ID` are marked invalid at `noodle/adapters/github_repository_issues.go:180-185`, but `preferredGitHubProjectIssueRows` computes winners without excluding those invalid rows (`:320-335`). Since an empty string is lexicographically smallest, the invalid row can become the preferred winner; the valid duplicate is then discarded by the winner check at `:252-254` while the invalid winner is discarded by the missing-ID validation.
   - Independent probe input: two otherwise valid rows for `owner/repo#7`, one with empty `id` and one with `id=PVTI_valid`.
   - Independent probe output: zero backlog rows. The valid row was suppressed.
   - Why it matters: this is deterministic and fail-closed, so it does not reintroduce stale closed issues, but one malformed duplicate can silently starve a valid open backlog item aside from a warning. Missing Project item IDs should already be impossible in real `gh project item-list` output, so this is low.
   - Lens: Skeptic (lead-applied)
   - Principle: boundary-discipline, serialize-shared-state-mutations
   - Recommendation: exclude rows already known to be invalid from duplicate-winner selection, or explicitly document and test the current poisoned-duplicate semantics.

## What went well

- Cached NDJSON is now treated as a schema-bearing projection rather than opaque trusted output. Invalid rows poison the whole fallback instead of being silently dropped into successful empty/partial output.
- Missing cached issue URLs are repaired canonically without weakening upstream state revalidation.
- Non-Issue Project item identity is now lossless and round-trippable.
- PullRequest scope is explicit and consistently enforced in both primary emission and cache validation.
- The high-severity primary-path outage invariant remains intact: unconfirmed issue states return before output encoding/stdout.
- Partial GraphQL stdout remains useful at alias granularity even when the CLI exits nonzero.
- Verified-empty output is explicit and round-trips without state lookups.
- Inventory truncation fails conservatively at the explicit bound.
- The live all-closed board produces exactly the expected legitimate empty output with no stderr noise.

## Lead judgment

1. **Accept finding 1 as medium.** It is a real primary-boundary fail-open in the same type/URL inconsistency class, but it requires malformed/noncanonical Project data and does not affect the current live board.
2. **Accept finding 2 as low.** It is real deterministic behavior, but it is conservative availability loss rather than emission of unverified or stale work.
3. **Reject raising finding 1 to high.** Valid GitHub issue rows carry positive numbers and canonical type; the defect requires malformed upstream metadata. It should be fixed as hardening, but it does not reproduce the prior production outage under valid data.
4. **Reject treating exact-1000 inventory failure as a defect.** It is deliberate conservative failure and avoids silent truncation.
5. **Reject treating acceptance of equivalent trailing-slash or zero-padded issue URLs as fail-open.** Those spellings still resolve to the same validated repository and issue, and cache fallback canonicalizes them.
6. **Reject any claim of cross-model consensus.** The mandated reviewer CLIs were unavailable and no substitute reviewer panel was used.
7. **Verdict remains PASS under the severity-based methodology because there is no high-severity finding.** The medium finding means malformed type/URL hardening is not complete end to end even though the cache-fallback residual itself is closed.

## Integration guidance

The follow-up head closes the specific malformed-cache canonical consistency, lossless non-Issue ID, and PullRequest semantics residuals while preserving the production stale-closed-issue invariants. Before declaring the broader malformed-metadata hardening complete end to end, fix finding 1 so primary Project rows cannot emit issue-shaped non-Issue URLs without verification. Finding 2 can be scheduled as lower-priority duplicate-edge hardening.

This review did not implement fixes, merge, close, mark ready, enable auto-merge, mutate issues, mutate Project items, run a local worktree merge, or modify the primary checkout's dirty/untracked user files.
