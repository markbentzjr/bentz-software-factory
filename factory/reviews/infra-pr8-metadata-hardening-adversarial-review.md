# Adversarial review: PR #8 metadata hardening

- PR: https://github.com/markbentzjr/bentz-software-factory/pull/8
- Branch: `recovery/infra-github-backlog-stale-closed-issues`
- Reviewed head: `7231e7f0acab4daba04a0c7280c7ca69ac1fdf95`
- Previously reviewed head: `1e387ca22961b36d443745fcc4902bd80c56a89d`
- Baseline artifact: `fc0339eeb7f9939edf8cb7a890a6842a97a08b37` on `recovery/infra-pr8-post-fix-review-20270101`
- Review mode: non-merging, review-only
- Date: 2027-01-01

## Intent

Harden the GitHub Project backlog adapter so inconsistent or malformed issue metadata fails closed before state lookup or emission, canonical issue URLs are checked against the same normalized repository used for upstream state reconciliation, duplicate Project rows cannot duplicate actionable output and have deterministic precedence, verified-empty cache output is represented explicitly without weakening fail-closed fallback, and the durable repository-scope note matches the adapter contract. The prior high-severity behavior must remain fixed: upstream-closed issues stay filtered, upstream-open issues remain actionable, partial nonzero GraphQL stdout preserves healthy aliases, unconfirmed Project state returns an error with zero stdout, malformed references do not become actionable, batching boundaries are correct, and cache fingerprint/age/revalidation behavior remains conservative.

## Verdict: PASS

No high-severity defect was found in the new hardening diff. The prior metadata-validation gaps are materially fixed, and independent probes confirmed the required fail-closed primary-path behavior. This is a limited-methodology PASS because the required opposite-model reviewer CLIs were unavailable; it is not cross-model consensus.

Three medium-severity residual risks remain: collision-prone downstream Project issue IDs, duplicate-row precedence resting on an unspecified `gh project item-list` ordering contract, and malformed cached issue rows being dropped into successful empty/partial cache fallback instead of invalidating the cache. Two low-severity robustness gaps are also recorded below.

## Cross-model reviewer execution constraint

The adversarial-review skill requires reviewers to run through the opposite model's CLI. I attempted both possible CLI paths rather than substituting same-model subagents:

```text
review_dir=/tmp/adversarial-review.qgz1SX
codex_exit=127 (/usr/bin/bash: line 1: codex: command not found)
claude_exit=127 (/usr/bin/bash: line 1: claude: command not found)
reviewer_cli=unavailable
```

`command -v codex`, `where.exe codex`, `command -v claude`, and `where.exe claude` also found neither executable. `skeptic.md` was not created; `architect.md` existed only as an empty shell redirection artifact. No reviewer output was available, and no subagent or internal delegation was substituted. The lens assignments below are lead-applied lenses, not independent cross-model reviewers.

## Evidence actually run

| Check | Result |
|---|---|
| `gh pr view 8 --json headRefOid` | `7231e7f0acab4daba04a0c7280c7ca69ac1fdf95`, newer than `1e387ca` |
| `git ls-remote origin recovery/infra-github-backlog-stale-closed-issues` | same reviewed head |
| `git ls-remote origin recovery/infra-pr8-post-fix-review-20270101` | baseline preserved at `fc0339eeb7f9939edf8cb7a890a6842a97a08b37` |
| `go test ./adapters -count=1` from `noodle/` | pass, `ok github.com/poteto/noodle/adapters` |
| `go vet ./adapters` from `noodle/` | pass, exit 0 |
| pristine post-probe rerun: `go test ./adapters -count=1 && go vet ./adapters` | pass |
| `git diff --check origin/main...HEAD` | pass, exit 0 |
| `git diff --check 1e387ca..HEAD` | pass, exit 0 |
| independent contract probe | pass: repository mismatch and URL mismatch stopped before GraphQL; duplicate rows emitted first copy only and one alias; closed filtered/open retained; total state outage errored with zero stdout; partial nonzero stdout preserved healthy alias only; 51 references split 50/1; verified-empty cache round-tripped; malformed Project reference was not emitted |
| independent negative edge probe | reproduced findings 1, 3, and 4 below |
| live `gh project item-list 2 --owner markbentzjr --format json --limit 100` | exit 0, 12 issue-backed rows |
| live GraphQL spot checks for Kyron #13/#21 and project-dashboard #1/#3 | all `CLOSED` |
| live read-only adapter run with cache redirected to a temporary path | exit 0, zero stdout bytes, zero stderr bytes; consistent with all 12 live Project issues being upstream-closed |
| temporary probe cleanup | both probe files removed; final `git status` had no probe residue |

No implementation files were modified. The only intentional file added by this review is this artifact.

## Independent invariant verification

1. **Top-level/content repository mismatch:** pass. A custom probe with top-level `owner/other`, content repository `owner/expected`, and internally consistent content URL emitted zero items, produced a warning, and made no GraphQL call. The implementation validates both fields before references are built at `noodle/adapters/github_repository_issues.go:156-176`, using the independent normalization in `noodle/adapters/github_project_items.go:107-125`.
2. **Canonical URL validation:** pass for present URLs, with finding 4 for missing URLs. A URL whose repository differed from the normalized repository used for reconciliation was skipped before GraphQL. The exact comparison is at `noodle/adapters/github_repository_issues.go:486-524`.
3. **Duplicate Project rows:** pass for exact duplicate upstream issue rows, subject to finding 2. A custom probe emitted only the first row and one GraphQL alias. Emission dedupe is at `noodle/adapters/github_repository_issues.go:226-229`.
4. **Verified-empty cache:** pass for the intended representation. `HasOutput` distinguishes presence from nonempty bytes at `noodle/adapters/github_projects.go:209-249`, and the independent probe round-tripped a successful empty projection through Project-fetch fallback with zero output and no state query. Finding 3 records a separate malformed-cache fail-closed gap.
5. **Brain note/README invariant:** pass. `noodle/brain/codebase/github-project-repository-scope.md` now states that any unconfirmed Project issue state fails the whole sync without stdout, that verified-empty cache presence is explicit, that duplicate rows use first-row precedence, and that repository/URL mismatches are skipped before state lookup or emission. These statements match the README contract.
6. **Closed/open behavior:** pass by probe. A closed upstream issue was omitted while an open upstream issue remained actionable. The live production run also emitted zero rows after direct checks showed the live Project's spot-checked issues were closed; no live open-issue proof was possible without mutating GitHub state.
7. **Partial nonzero GraphQL stdout:** pass by probe. Healthy alias `issue0` remained `OPEN`; missing alias `issue1` stayed unconfirmed and warnings were produced. The lookup loop at `noodle/adapters/github_repository_issues.go:306-351` preserves per-alias results rather than discarding valid stdout.
8. **Unconfirmed Project state:** pass by probe. The sync returned an error and zero stdout bytes. The error is produced before encoding at `noodle/adapters/github_repository_issues.go:270-277` and returned before output writing in `syncGitHubProjectBacklogWithSettings`.
9. **Malformed references:** pass for the tested missing/invalid metadata cases. Invalid rows are not emitted or state-queried. Finding 4 questions whether an absent canonical URL should also be treated as malformed.
10. **Batching:** pass by probe. 51 references in one repository produced two queries with 50 and 1 aliases. Batching is at `noodle/adapters/github_repository_issues.go:298-305`.
11. **Cache fingerprint/age/revalidation:** pass for normal valid cache entries. Existing tests cover fingerprint scope/output coupling, TTL and fixed maximum age, revalidation, and closed cached issue removal; the implementation rejects fingerprint mismatch, absent explicit output, negative age, and over-age cache entries.

## Findings

1. **[medium] Downstream Project issue IDs are collision-prone for valid repository names.**
   - Evidence: `githubProjectBacklogID` builds `gh-<owner>-<repo>-<number>` through `sanitizeGitHubToken` (`noodle/adapters/github_project_items.go:76-85`). The sanitizer lowercases and rewrites every non-alphanumeric run to `-` (`github_project_items.go:149-165`). Valid distinct repositories such as `owner/a_b` and `owner/a-b` therefore produce the same downstream ID.
   - Probe result: two open Project rows for `owner/a_b#1` and `owner/a-b#1` emitted two items, both with `id="gh-owner-a-b-1"`.
   - Why it matters: duplicate actionable IDs defeat the uniqueness assumption downstream even though exact duplicate upstream rows are now deduplicated. `findGitHubProjectItem` also resolves by this ID, so completion/edit operations can select the first colliding row rather than the intended repository.
   - Lens: Skeptic (lead-applied)
   - Principle: prove-it-works, serialize-shared-state-mutations
   - Recommendation: use the collision-resistant canonical `githubrepo.IssueID` form for issue-backed Project rows, or otherwise encode owner/repository losslessly. Add a regression fixture with dot/underscore/hyphen repository collisions. If the legacy ID must remain externally visible, include a separate collision-resistant canonical key and use that for reconciliation/completion.

2. **[medium] Duplicate-row precedence is deterministic only for one already materialized response, not under a documented Project ordering contract.**
   - Evidence: the implementation emits the first duplicate encountered in the `projectItems` slice (`noodle/adapters/github_repository_issues.go:198-239`), and the README/brain note call this “first row in Project order.” However, the installed `gh project item-list --help` and the online CLI manual document filtering and limits but no ordering guarantee. The gh CLI's ProjectItems GraphQL connection is paginated without an explicit `orderBy` in the inspected upstream source.
   - Why it matters: GitHub Projects can have multiple views and orderings; “Project order” is not obviously a single canonical ordering. If duplicate rows carry different Factory Stage, priority, or title metadata, the chosen copy can depend on unspecified API response ordering.
   - Lens: Architect (lead-applied)
   - Principle: boundary-discipline, foundational-thinking
   - Recommendation: either prove and cite a stable ordering contract for `gh project item-list`, or stop calling it Project order and define an explicit deterministic tie-breaker in the adapter (for example canonical issue ID plus a documented Factory Stage rank and project item ID). The current exact-duplicate probe proves slice-order behavior, not upstream ordering stability.

3. **[medium] Malformed cached issue rows are dropped, allowing successful empty or partial cache fallback.**
   - Evidence: malformed cached JSON lines and cached issue rows with invalid repository/number are warnings plus `continue` (`noodle/adapters/github_repository_issues.go:393-408`). Because they never enter `references`, the unconfirmed-state failure at `github_repository_issues.go:436-450` does not fire.
   - Probe result: a cached line with `repository="not a repository"`, `issue_number=1`, and `content_type="Issue"` reconciled to empty output with `err=<nil>`. When followed by a valid cached issue, the malformed line was silently absent while the valid line was emitted.
   - Why it matters: this weakens the documented fallback claim that partial or unverified cached issue data fails rather than producing empty/partial output. The normal current writer should not generate such rows, and fingerprint/atomic writes make accidental occurrence unlikely, so this is medium rather than high. But the cache file is still a boundary input and should fail closed when its own issue references are malformed.
   - Lens: Skeptic (lead-applied)
   - Principle: boundary-discipline, fix-root-causes
   - Recommendation: treat malformed cached backlog lines and invalid cached issue references as cache-validation errors. Do not emit any fallback output when they are present; add regression probes for malformed-only and malformed-plus-valid caches.

4. **[low] A missing canonical issue URL is accepted and emitted rather than treated as incomplete metadata.**
   - Evidence: URL validation runs only when `content.url` is nonempty (`noodle/adapters/github_repository_issues.go:486-490`).
   - Probe result: an otherwise valid `type="Issue"` row with repository and number but no URL passed `projectItemRepositoryIssueID`, was state-verified, and emitted without `issue_url`/`url`.
   - Why it matters: repository and number are enough for upstream state reconciliation, so this is not a stale-closed-issue fail-open. It is still incomplete canonical metadata for downstream routing and means the URL cross-check is optional.
   - Lens: Skeptic (lead-applied)
   - Principle: boundary-discipline
   - Recommendation: either require `content.url` for `type="Issue"` and fail closed when absent, or explicitly document that URL absence is supported and synthesize a canonical URL from the already normalized repository and positive issue number before emission.

5. **[low] Project inventory is silently capped at 100 rows.**
   - Evidence: `listGitHubProjectItems` hard-codes `--limit 100` (`noodle/adapters/github_projects.go:258-264`). The README documents a 100-issue cap for linked repository feeds but not the Project-board cap.
   - Why it matters: a larger Project silently loses rows beyond the first response window. This does not weaken closed-issue verification for fetched rows, but it can make successful output incomplete.
   - Lens: Architect (lead-applied)
   - Principle: foundational-thinking, prove-it-works
   - Recommendation: paginate or request an explicitly justified larger limit, compare `totalCount` where available, and fail or warn when inventory is truncated. Document whichever contract is chosen.

## What went well

- The top-level/content repository validation now happens before reference construction and before state lookup, not after emission.
- The canonical URL check uses the same normalized repository as the state reconciliation ID.
- Exact duplicate upstream issue rows are deduplicated both for lookup and emission in the tested path.
- Verified-empty output now has explicit cache presence instead of relying on nonempty output bytes.
- The cache projection version was incremented, preventing looser prior projections from being reused.
- The primary-path outage invariant remains intact: verification failure returns before encoding or stdout emission.
- Partial GraphQL data handling remains per-alias and does not discard healthy aliases merely because `gh` exits nonzero.
- The brain repository-scope note now mirrors the fail-closed invariant and is directly asserted by a regression test.

## Lead judgment

1. **Accept finding 1.** This is a real valid-input collision in externally visible IDs. It is not introduced by the hardening commit and does not reopen the stale-closed upstream issue outage, so it is medium rather than high.
2. **Accept finding 2, with some uncertainty about gh internals.** The implementation is deterministic for a fixed input slice, but the stronger “Project order” claim is not proven by the CLI contract I could inspect. If maintainers can prove gh returns a canonical project ordering, downgrade this to low documentation risk; otherwise define precedence inside the adapter.
3. **Accept finding 3.** The trigger is narrow because current cache writers should only produce valid rows, but the behavior directly contradicts the fail-closed fallback posture for a boundary input. Medium is appropriate; high would overstate the practical exploitability.
4. **Accept finding 4 as low.** Missing URLs do not bypass state verification, but they weaken canonical metadata completeness and downstream routing.
5. **Accept finding 5 as low.** It is a preexisting scale/completeness limitation rather than a hardening regression.
6. **Reject treating acceptance of trailing-slash or zero-padded issue URLs as a substantive fail-open.** Those forms identify the same repository and issue after validation; canonical formatting could be stricter, but the security-relevant repository/number comparison still holds.
7. **Reject treating the deliberate whole-sync failure on partial upstream verification as a regression.** It is stricter than partial availability, but it is the documented fail-closed contract and preserves zero stdout on unconfirmed state.
8. **Reject any claim of cross-model consensus.** Both required reviewer CLIs were unavailable. This verdict is the lead reviewer's independent adversarial assessment only.

## Integration guidance

The new head addresses the medium top-level/content repository mismatch, duplicate output rows, verified-empty cache representation, and brain-documentation gaps accepted in the prior PASS artifact. I found no regression in the already fixed high-severity outage behavior and no new high-severity blocker. Before calling metadata hardening complete, the most important follow-ups are findings 2 and 3 because they bear directly on deterministic duplicate precedence and fail-closed cache fallback. Finding 1 is also worth fixing because it is a real collision in valid input, but it is broader legacy ID design rather than a regression introduced by this hardening stage.

This review did not implement fixes, merge, close, mark ready, enable auto-merge, mutate issues, or mutate Project items.
