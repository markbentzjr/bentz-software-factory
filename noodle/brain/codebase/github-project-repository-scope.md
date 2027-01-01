# GitHub project repository scope

- Noodle's factory adapter stores repository scope in `.noodle/github-repositories.json`.
- `excluded_project_repositories` filters Project-board items only. An explicit `issue_sources` entry remains active until unlinked.
- Linked sources require `WRITE`, `MAINTAIN`, or `ADMIN` from `gh repo view` when linked and before every backlog sync.
- Access checks run before reading the sync cache. A revoked source cannot reappear from cached backlog output.
- Project issue state is re-read from GitHub in repository batches on every sync. Closed issues are omitted. Any unconfirmed Project issue state fails the whole sync without stdout; warning-only success must not be reintroduced.
- Cache output is only a fallback when the Project fetch fails. Fallback age is capped at five minutes and issue state is revalidated before any cached issue is emitted. The fingerprint covers the projection version, Project owner and number, repository settings, local issue-completion state, and serialized output. Cache presence is explicit so fingerprinted verified-empty output can fall back without weakening fail-closed validation. Malformed cached NDJSON lines or invalid cached issue references invalidate the entire cache and produce no fallback output.
- Duplicate Project rows for the same upstream issue do not depend on `gh project item-list` response ordering. The adapter-defined winner is the row with the lexicographically smallest Project item ID, with the complete serialized row as deterministic tie-breaker when IDs are empty or equal; no Factory Stage precedence is inferred.
- Issue-backed Project rows use losslessly encoded normalized `owner/repo` plus issue number in external backlog IDs. Dot, underscore, and hyphen differences in valid repository names therefore cannot collapse into one downstream ID. If `content.url` is absent, the canonical issue URL is synthesized from the normalized repository and positive issue number; present URLs must match that identity.
- Project inventory is fetched through the `gh` CLI's pagination up to an explicit 1000-row safety bound. Reaching the bound fails closed as potentially truncated and does not use cache fallback.
- Top-level Project row repository metadata and issue content repository metadata are normalized independently. If both are present and differ, or the canonical issue URL disagrees with the normalized repository, the row is skipped with a warning before state lookup or emission.
- `context canceled` in a `sync.degraded` event comes from the loop's context-aware adapter runner being canceled. The GitHub adapter's own 45-second timeout would report `context deadline exceeded`; repeated cancellation is not evidence of an adapter timeout bug.
- Direct issues use stable IDs derived from normalized `owner/repo` and issue number. Their metadata includes `repository_url` and `issue_url`, so the scheduler routes them through `factory-issue`.
- Direct issue completion is local in `.noodle/github-repository-issues.json`; it does not close GitHub issues.
- Unlinking a source clears its local completion markers. If Noodle cannot clear those markers, the API restores the source instead of reporting a partial unlink.
- The dashboard page is `/repositories`. **Re-scan** clears completion markers for one linked source.
- Failures in one linked feed should not discard Project-board items or healthy feeds. Report them on stderr so the backlog runner carries them into scheduler warnings, and never cache partial results or reuse cache after access verification fails.
