# Adapters

This is not part of Noodle itself. These are the Noodle project's own backlog adapters — the scripts that Noodle uses to manage its own `brain/todos.md` backlog when running Noodle on itself. The default for new projects is `todos.md` (see `defaults/adapters/`).

Other projects using Noodle write their own adapters (conventionally at `adapters/`).

## GitHub Projects backlog adapter

This checkout also contains the Bentz Software Factory adapter in `github_projects.go`. It syncs GitHub Projects v2 items from project `2` owned by `markbentzjr` by default. Override with `NOODLE_GITHUB_PROJECT_OWNER` and `NOODLE_GITHUB_PROJECT_NUMBER` when testing another board.

Commands:

- `github-projects-sync` — emits NDJSON backlog items with target repository, issue URL, Factory Stage, labels, priority, and full issue body.
- `github-projects-done` — resolves the Noodle backlog ID and sets both `Factory Stage` and `Status` to `Done`.
- `github-projects-add` — creates a draft project item.
- `github-projects-edit` — edits the underlying issue title, or the draft item title for draft items.

The adapter uses the authenticated `gh` CLI; it does not store a token itself.
