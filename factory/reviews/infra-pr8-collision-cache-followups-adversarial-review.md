# Adversarial review: PR #8 collision and cache-fallback follow-ups

- PR: https://github.com/markbentzjr/bentz-software-factory/pull/8
- Branch: `recovery/infra-github-backlog-stale-closed-issues`
- Reviewed head: `b1844bcf4fbdec1ab09312043d1b9ef4020baa68`
- Prior reviewed head: `7231e7f0acab4daba04a0c7280c7ca69ac1fdf95`
- Head relationship: `7231e7f0acab4daba04a0c7280c7ca69ac1fdf95` is an ancestor of `b1844bcf4fbdec1ab09312043d1b9ef4020baa68` (`git merge-base --is-ancestor` exit 0)
- Prior review artifact: `factory/reviews/infra-pr8-metadata-hardening-adversarial-review.md` at `fe144a36bd468ef570b9d10b0dc96b11adaf72ca` on `recovery/infra-pr8-metadata-hardening-review-20270101`
- Review mode: non-merging, review-only
- Date: 2027-01-01

## Intent

Close the remaining PR #8 adapter correctness gaps without regressing the stale-closed-issue fix: issue-backed Project rows must have collision-resistant downstream identity, duplicate Project rows must have deterministic precedence independent of undocumented `gh project item-list` ordering, malformed cache input must fail closed rather than produce empty/partial output, missing canonical issue URLs must have explicit semantics, and Project inventory truncation must not silently produce incomplete output. The core production invariants must remain intact: upstream-closed Kyron issues #13-#21 do not reappear, genuinely open upstream issues remain actionable, malformed Project metadata fails closed, partial CLI/GraphQL failures do not corrupt whole batches, cache fallback is explicit and verified, primary-path upstream state failure cannot produce a successful authoritative empty backlog, and verified-empty cache output remains representable.

## Verdict: PASS

PASS, limited methodology: no high-severity defect was found in the reviewed head, and the core production invariants held under live and independent probes. This is not cross-model consensus because neither required opposite-model reviewer CLI is installed.

The prior collision, duplicate-ordering, missing-URL, and inventory-truncation findings are closed. The malformed-cache finding is only partially closed: the originally reported empty/partial fallback behavior is fixed, but cache-boundary validation still does not enforce canonical internal consistency (finding 1). Two low-severity adjacent robustness gaps are also recorded. Under the severity gate in the adversarial-review methodology these do not block PASS; if the factory's merge policy requires every medium correctness gap to be closed before integration, finding 1 remains a required follow-up.

## Cross-model reviewer execution constraint

The adversarial-review skill requires reviewers to run through the opposite model's CLI. I did not substitute same-model subagents or internal delegation. The required CLIs were unavailable:

```text
review_dir=/tmp/adversarial-review.FgY0aA
codex_exit=127 (/usr/bin/bash: line 1: codex: command not found)
claude_exit=127 (/usr/bin/bash: line 1: claude: command not found)
reviewer_cli=unavailable
```

`command -v` and `where.exe` found neither `codex` nor `claude`. `npx --no-install @openai/codex --version` and `npx --no-install @anthropic-ai/claude-code --version` also reported missing packages. `skeptic.md` existed only as a zero-byte shell redirection artifact; no reviewer output existed. Lens labels below are lead-applied lenses, not independent cross-model reviewers.

## Evidence actually run

| Check | Result |
|---|---|
| `gh pr view 8 --json headRefOid` | `b1844bcf4fbdec1ab09312043d1b9ef4020baa68` |
| prior-head ancestry check | pass, fast-forward descendant of `7231e7f` |
| `go test ./adapters -count=1` | pass, `ok github.com/poteto/noodle/adapters` |
| `go vet ./adapters` | pass, exit 0 |
| pristine post-probe `go test ./adapters -count=1 && go vet ./adapters` | pass |
| `git diff --check origin/main...HEAD` | pass |
| live `gh project item-list 2 --owner markbentzjr --format json --limit 1000` | exit 0, `totalCount=12`, `len(items)=12`, 12 issue-backed rows |
| live GraphQL Kyron #13-#21 | all `CLOSED` |
| live GraphQL project-dashboard #1-#3 | all `CLOSED` |
| live partial GraphQL probe: Kyron #13 plus nonexistent #99999 | `gh` exit 1 with partial stdout containing `issue0.state=CLOSED` and `issue1=null` |
| live read-only adapter run with cache redirected to temporary path | exit 0, zero stdout bytes, zero stderr bytes; cache contained `output=""`, `has_output=true` |
| independent collision probe | pass: `owner/a_b#1`, `owner/a-b#1`, and `owner/a.b#1` emitted three distinct losslessly decodable IDs |
| independent duplicate-order probe | pass: both row orders chose `PVTI_aaa` / `winner title` |
| independent cache malformed-input probe | pass for malformed JSON, invalid repository, missing type with number, and malformed-plus-valid: error, zero output, zero GraphQL calls |
| independent cache consistency probe | reproduced finding 1 |
| independent draft-ID collision probe | reproduced finding 2 |
| independent core-invariant probes | pass for closed/open filtering, primary outage zero stdout, partial nonzero GraphQL stdout alias preservation, metadata mismatch fail-closed/no state query, verified-empty cache fallback, cache outage zero output, and 50/1 batching |
| independent inventory probe | pass: 999 draft rows succeeded; 1000 rows failed closed with zero output |
| temporary probe cleanup | probe files removed; final focused test/vet rerun passed |

No implementation files were modified. The only intentional persistent file added by this review is this artifact.

## Closure status for prior residual findings

1. **Collision-resistant downstream Project issue identity: CLOSED.**
   `githubProjectBacklogID` now derives issue-backed Project row IDs from base64url-encoded normalized `owner/repo` plus issue number rather than lossy token sanitization (`noodle/adapters/github_project_items.go:80-91`). The independent probe emitted these distinct IDs and decoded them losslessly:
   - `gh-project-issue-b3duZXIvYV9i-1` -> `owner/a_b`
   - `gh-project-issue-b3duZXIvYS1i-1` -> `owner/a-b`
   - `gh-project-issue-b3duZXIvYS5i-1` -> `owner/a.b`

2. **Deterministic duplicate-row precedence independent of undocumented CLI ordering: CLOSED.**
   `preferredGitHubProjectIssueRows` chooses a winner by adapter-defined precedence rather than input slice order (`noodle/adapters/github_repository_issues.go:288-316`). In both `a-first` and `z-first` independent probes the emitted row was `PVTI_aaa` with `winner title` and Factory Stage `Ready`. The chosen semantics are arbitrary but explicit and deterministic; the README and brain note no longer claim undocumented Project order.

3. **Malformed cache input fails closed rather than producing empty/partial output: PARTIALLY CLOSED.**
   The originally reported behavior is fixed for syntactically malformed lines, missing IDs, missing issue content types, and invalid cached issue repositories/numbers. Independent malformed-only and malformed-plus-valid probes returned an error, emitted zero bytes, and made no GraphQL state call. However, the cache validator checks only `id`, `repository`, `issue_number`, and `content_type`; it does not validate canonical internal consistency of the row. Finding 1 records the remaining fail-open cases.

4. **Canonical missing-URL semantics: CLOSED in the primary path.**
   An independent probe with `Owner/Repo.Name` issue #12 and no `content.url` emitted normalized repository `owner/repo.name` and synthesized `https://github.com/owner/repo.name/issues/12`. Present URLs remain validated. Finding 1 records that cache fallback does not enforce the same canonical invariant for already serialized rows.

5. **Project inventory truncation behavior: CLOSED.**
   The adapter now requests `--limit 1000` and fails closed when `len(items) >= 1000` (`noodle/adapters/github_projects.go:267-285`). Independent probes showed 999 rows succeeding and 1000 rows failing with zero output. The installed gh CLI is v2.103.3; its v2.103.3 `ProjectItems` implementation paginates through `paginateAttributes` up to the requested limit rather than issuing only one 100-node page. Reaching exactly 1000 rows fails even when the board might contain exactly 1000 rows; that is conservative availability loss, not silent truncation, and is documented.

## Independent regression verification of production invariants

1. **Upstream-closed Kyron issues #13-#21 must not reappear:** pass. Live GraphQL returned `CLOSED` for all nine issues. The live Project had all nine rows, and the live adapter emitted zero stdout bytes with empty stderr.
2. **Genuinely open upstream issues remain actionable:** pass by independent probe. A closed Kyron #13 row was filtered while open `owner/repo#7` remained the single emitted item. No live open-issue probe was possible because the current live Project's issue-backed rows are all closed and the review could not mutate GitHub state.
3. **Malformed/inconsistent Project metadata fails closed:** pass. A top-level/content repository mismatch emitted zero bytes and made zero GraphQL calls; the row was skipped with a warning before state lookup.
4. **Partial GitHub/CLI failures do not have batch-wide lookup corruption:** pass. Using the real production-shaped partial stdout for one open alias and one missing alias plus a nonzero CLI error, `lookupGitHubIssueStates` preserved `issue0=OPEN` and did not invent a state for the missing alias. A live `gh api graphql` probe confirmed that real partial-error behavior matches the fixture shape.
5. **Primary path cannot emit successful authoritative empty output when state lookup fails:** pass. A total state outage for the only actionable Project issue returned `upstream issue-state verification incomplete` with zero stdout bytes.
6. **Cache fallback is explicit and verified:** pass for well-formed cache rows. A canonical open cached issue round-tripped only after one GraphQL state lookup; a cache-state outage returned an error with zero fallback output. Finding 1 limits this for internally inconsistent cache rows.
7. **Verified-empty cache output remains representable:** pass both live and by probe. The live run wrote a cache entry with `output=""` and `has_output=true`; a fallback probe with that shape succeeded with zero output and zero GraphQL calls.
8. **Batching boundaries remain correct:** pass. 51 issue references produced two GraphQL calls with 50 and 1 aliases.

## Findings

1. **[medium] Cache fallback validates issue references but not canonical row consistency, so malformed cache rows can still be emitted unverified or with wrong routing metadata.**
   - Evidence: `reconcileCachedGitHubProjectOutput` validates only the presence of a nonempty `id` plus the `repository`/`issue_number`/`content_type` fields needed to build a state reference (`noodle/adapters/github_repository_issues.go:416-520`). It does not compare `issue_url` or `url` with the validated repository/number, does not require or synthesize the canonical URL, does not validate that the backlog ID matches the issue identity, and does not reject type/URL inconsistencies for non-`Issue` rows.
   - Independent probe results:
     - a cached `Issue` row for `markbentzjr/project-dashboard#2` with no `issue_url` succeeded and emitted the row without a URL after one GraphQL call;
     - the same row with `issue_url=https://github.com/other/repo/issues/99` succeeded and emitted that inconsistent URL after one GraphQL call;
     - the same row with `id=gh-legacy-or-corrupt-id` succeeded and emitted the noncanonical ID;
     - a row marked `content_type=PullRequest` but carrying an `/issues/2` URL succeeded with zero GraphQL calls, bypassing upstream state revalidation entirely.
   - Why it matters: the cache file is a boundary input and the new contract says malformed cached data invalidates fallback. These rows are internally inconsistent with the adapter's canonical primary-path projection. A malformed row can therefore re-enter downstream routing with missing or wrong canonical metadata, and a type-corrupted issue-shaped row can avoid state verification. The practical trigger is narrow because the current writer should not produce these rows and fingerprint mismatch catches ordinary corruption, so this is medium rather than high.
   - Lens: Skeptic (lead-applied)
   - Principle: boundary-discipline, prove-it-works, fix-root-causes
   - Recommendation: treat cached NDJSON as a versioned projection schema, not opaque lines. For issue-backed rows, validate canonical ID, repository, number, `content_type`, and issue URL as one consistent identity; require or synthesize the canonical URL exactly as the primary path does. Reject type/URL inconsistencies and malformed non-issue repository metadata instead of passing rows through. Add regression probes for missing URL, wrong URL, wrong ID, and non-Issue type with an issue URL.

2. **[low] Non-issue Project item IDs remain collision-prone because draft/item IDs are still lossily sanitized.**
   - Evidence: issue-backed rows now use lossless repository encoding, but other rows still use `gh-item-` plus `sanitizeGitHubToken(item.ID)` (`noodle/adapters/github_project_items.go:80-91`). The sanitizer lowercases and rewrites every non-alphanumeric run to `-` (`github_project_items.go:155-169`). Live Project item IDs contain both `_` and `-` (for example `PVTI_lAHOAq86Os4Bxok3zhWh_tY` and `PVTI_lAHOAq86Os4Bxok3zhWh_-g`), so these are not hypothetical characters.
   - Independent probe result: synthetic draft rows `PVTI_ABC-def` and `PVTI_abc_def` both emitted `gh-item-pvti-abc-def` in the same backlog output.
   - Why it matters: downstream completion/edit lookup can select the first colliding Project item rather than the intended draft. Opaque GitHub IDs make collisions unlikely, but the identifier transformation is not injective for valid-shaped input. This is adjacent to, but outside, the closed issue-identity residual.
   - Lens: Skeptic (lead-applied)
   - Principle: prove-it-works, boundary-discipline
   - Recommendation: encode the raw Project item ID losslessly (for example base64url) in the external backlog ID, or use the raw Project item ID itself when the wire format permits it. Add underscore/hyphen/case collision regressions.

3. **[low] Pull Request Project rows are emitted without upstream state verification or an explicit scope decision.**
   - Evidence: `projectItemIsIssueBacked` treats only `Issue` content as state-verified (`noodle/adapters/github_repository_issues.go:523-535`). A `PullRequest` row with a `/pull/` URL is therefore appended as ordinary backlog without checking whether the upstream pull request is open, merged, or closed.
   - Why it matters: if PR rows are intended backlog items, stale closed/merged PRs can persist; if they are not intended, they should probably be skipped rather than emitted as unverified actionable work. The live board currently has only issue-backed rows, and the reviewed production invariants are issue-specific, so this is low and not a regression.
   - Lens: Architect (lead-applied)
   - Principle: foundational-thinking, boundary-discipline
   - Recommendation: make the contract explicit. Either document and enforce that PullRequest rows are out of scope, or implement pull-request state verification with a separate GraphQL lookup and fail-closed semantics.

## What went well

- Issue-backed Project identity is now lossless for dot/underscore/hyphen repository names and remains round-trip decodable.
- Duplicate-row precedence is deterministic across reversed input order and no longer depends on undocumented CLI ordering.
- The original malformed-cache empty/partial fallback failure is fixed for malformed JSON, invalid references, missing type metadata, and malformed-plus-valid caches.
- Missing issue URLs are synthesized canonically in the primary path while present URLs remain cross-checked.
- Inventory handling is conservative: the 1000-row boundary fails rather than silently truncating or using fallback.
- The high-severity primary-path outage invariant remains intact: state verification failure returns before encoding/stdout.
- Partial GraphQL stdout remains useful at alias granularity even when `gh` exits nonzero.
- Verified-empty output round-trips explicitly through `has_output`, and the live adapter produced exactly that shape for the current all-closed board.
- The projection version was incremented, preventing looser prior cache projections from being reused.

## Lead judgment

1. **Accept finding 1.** It is a real remaining cache-boundary fail-open, directly adjacent to the residual the branch intended to close. It is medium because current writers should produce canonical rows and fingerprint validation catches ordinary corruption; it is not evidence that normal valid production data currently reintroduces closed issues.
2. **Accept finding 2 as low.** It is a real non-injective transformation of valid-shaped Project item IDs, but collisions require GitHub's opaque IDs to differ only in case/underscore/hyphen normalization and are much less likely than the repository-name collision already fixed.
3. **Accept finding 3 as low scope ambiguity.** It is outside the explicitly stated Kyron-issue invariants, but the adapter should not leave PR semantics implicit if PR rows can appear on the board.
4. **Reject treating exact-1000 failure as a correctness defect.** It is deliberate conservative behavior and is preferable to silent truncation; at most it is documented availability cost.
5. **Reject treating acceptance of trailing-slash or zero-padded issue URLs as a fail-open.** They still identify the same repository and issue after validation.
6. **Reject any claim of cross-model consensus.** The mandated reviewer CLIs are unavailable, and no substitute reviewer panel was used.
7. **Verdict remains PASS under the severity-based methodology because there is no high-severity finding.** Finding 1 means the malformed-cache residual is only partially closed even though it does not block this PASS.

## Integration guidance

The follow-up head materially closes the collision, duplicate-ordering, missing-URL, and inventory-truncation gaps and preserves the production stale-closed-issue fix. Before declaring cache fallback hardening complete, fix finding 1 by validating cached rows as a canonical projection schema. Findings 2 and 3 can be scheduled as lower-priority adjacent hardening unless factory policy requires all downstream IDs and content types to have explicit verified semantics before merge.

This review did not implement fixes, merge, close, mark ready, enable auto-merge, mutate issues, mutate Project items, or modify the primary checkout's dirty user files.
