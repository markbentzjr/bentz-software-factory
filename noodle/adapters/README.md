# Adapters

This is not part of Noodle itself. These are the Noodle project's own backlog adapters — the scripts that Noodle uses to manage its own `brain/todos.md` backlog when running Noodle on itself. The default for new projects is `todos.md` (see `defaults/adapters/`).

Other projects using Noodle write their own adapters (conventionally at `adapters/`).

## GitHub Projects backlog adapter

This checkout also contains the Bentz Software Factory adapter in `github_projects.go`,
`github_project_items.go`, `github_project_graphql.go`, and
`github_repository_issues.go`. It syncs GitHub Projects v2 items from project `2` owned by
`markbentzjr` by default. Override
`NOODLE_GITHUB_PROJECT_OWNER` and `NOODLE_GITHUB_PROJECT_NUMBER` when testing another board.

Commands:

- `github-projects-sync` — emits NDJSON backlog items with target repository, issue URL, Factory Stage, labels, priority, and full issue body.
- `github-projects-done` — resolves the Noodle backlog ID and sets both `Factory Stage` and `Status` to `Done`.
- `github-projects-add` — creates a draft project item.
- `github-projects-edit` — edits the underlying issue title, or the draft item title for draft items.

The adapter uses the authenticated `gh` CLI; it does not store a token itself.

Use the dashboard's **Repositories** page to configure repository scope. Project-board
repositories are included by default. Exclusions apply only to board items, so an
explicitly linked feed remains active. Noodle checks linked repositories with
`gh repo view` before saving and before each backlog sync. It accepts `WRITE`, `MAINTAIN`,
or `ADMIN` access without requiring ownership. Noodle stores the selection in
`.noodle/github-repositories.json`.

The adapter reads linked feeds with `gh api --paginate` over the open-issues endpoint, so
repositories with more than 100 open issues are fully covered. Project inventory uses the
GraphQL-paginated item fetch with an explicit 1000-row safety bound. Reaching that bound
fails the sync as potentially truncated rather than silently emitting an incomplete board
or reusing cache fallback.
Issue-backed Project rows use losslessly encoded `owner/repo` plus issue number in their
external IDs, so dots, underscores, and hyphens in valid repository names cannot collide.
Draft and other non-issue Project rows use base64url-encoded raw Project item IDs, so case,
underscore, and hyphen differences cannot collide. PullRequest rows are outside the backlog
contract: they are not emitted or state-verified as issues, and the adapter skips them with
a warning rather than presenting unreviewed pull requests as actionable work. When an
issue-backed Project row omits `content.url` but has a valid normalized repository and
positive issue number, the adapter synthesizes the canonical
`https://github.com/owner/repo/issues/<number>` URL before emission; present URLs are
still validated against that repository and number.

The adapter deduplicates Project-board and linked items by canonical upstream issue
identity and normalized issue URL. When duplicate Project rows reference the same upstream
issue, the adapter does not depend on Project response ordering or infer Factory Stage
precedence. Among valid rows, the row with the lexicographically smallest nonempty Project
item ID is authoritative; the complete serialized row breaks ties for equal IDs. Rows
without item IDs are invalid and cannot suppress valid duplicates. Later copies are not
emitted. Completing a linked issue
closes the GitHub issue and any matching Project item before recording local completion.
**Re-scan** clears one repository's markers so Noodle can consider its open issues again.

The successful-output cache is an offline fallback, not a positive cache: every normal sync
fetches fresh Project data. The cached output is used only when the Project item fetch fails,
and only within the bounded fallback age. Cache presence is explicit, so a fingerprinted
verified-empty backlog can round-trip without treating an absent cache as valid output.
Cached issue rows are re-checked against upstream issue state before they are emitted; if any
cached issue state cannot be confirmed during an outage, the sync fails instead of emitting an
empty, partial, or unverified backlog. Cached NDJSON is a versioned projection schema, not
opaque lines. Issue rows must carry canonical normalized repository metadata, a positive
issue number, exact `Issue` type, and a canonical Project or linked-repository issue ID.
Missing issue URLs are repaired with the canonical URL; URLs already present must identify
the same repository and issue, and fallback rewrites equivalent spellings to canonical form.
Rows with wrong URLs, noncanonical IDs, inconsistent type and URL shape, PullRequest rows,
or malformed non-issue repository metadata invalidate the cache boundary input entirely:
fallback emits no output rather than dropping the malformed rows and succeeding with an
empty or partial backlog.

Issue-backed Project rows are authoritative only after their upstream issue state is verified.
If any such row cannot be verified, the sync fails without emitting partially confirmed output.
A successful empty response therefore represents a genuinely empty actionable backlog: every
issue-backed reference was confirmed closed, filtered, or locally completed, or there were no
actionable Project rows.
