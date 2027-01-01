# GitHub project repository scope

- Noodle's factory adapter stores repository scope in `.noodle/github-repositories.json`.
- `excluded_project_repositories` filters Project-board items only. An explicit `issue_sources` entry remains active until unlinked.
- Linked sources require `WRITE`, `MAINTAIN`, or `ADMIN` from `gh repo view` when linked and before every backlog sync.
- Access checks run before reading the sync cache. A revoked source cannot reappear from cached backlog output.
- The sync cache fingerprint includes the Project owner and number, repository settings, and local issue-completion state. Cache files without a fingerprint are ignored.
- Direct issues use stable IDs derived from normalized `owner/repo` and issue number. Their metadata includes `repository_url` and `issue_url`, so the scheduler routes them through `factory-issue`.
- Direct issue completion closes the GitHub issue, finishes any active Project item for the same repository and issue number, then writes `.noodle/github-repository-issues.json`. The local marker is last so failed remote writes can retry on later cycles.
- Unlinking a source clears its local completion markers. If Noodle cannot clear those markers, the API restores the source instead of reporting a partial unlink.
- The dashboard page is `/repositories`. **Re-scan** clears completion markers for one linked source.
- Failures in one linked feed should not discard Project-board items or healthy feeds. Report them on stderr so the backlog runner carries them into scheduler warnings, and never cache partial results or reuse cache after access verification fails.
- Project item reads and linked issue reads are fully paginated. `gh project item-list` cannot page past 100, so items come from `gh api graphql` on the `projectV2.items` connection (owner resolved as user or organization), and linked issues come from `gh api --paginate repos/<repo>/issues?state=open` with pull requests filtered out.
