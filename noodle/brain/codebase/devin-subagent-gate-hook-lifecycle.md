# Devin Subagent-Gate Hook Lifecycle

- Devin command hooks run through a configured shell; `shell: "bash"` selects Bash, and exit code `2` blocks the action.
- Hook commands are shell text, not argv arrays. Keep generated command tokens shell-neutral; encode filesystem arguments (for example as hex) instead of quoting arbitrary paths with a language-specific quoting function.
- Prepend the resolved Noodle binary directory to the dispatched Devin process `PATH`; invoke the hook binary by its stable command name.
- Devin hooks inherit the parent Devin process environment. `NOODLE_SESSION_ID` lets each project-local gate entry ignore calls belonging to another live session sharing the same checkout.
- Gate entries need both `shell: "bash"` and `fail_closed: true`; removing either changes whether they run or whether hook failures block.
- Worktree cleanliness checks may ignore only exact managed gate entries. Preserve foreign hooks, staged changes, and unrelated `.devin` files as dirty.
- Use a kernel-backed lock and atomic file replacement for shared hook/counter state. Remove dead-session entries and interrupted atomic-write temp files idempotently, but validate temp contents before treating them as generated or deleting them.
- Treat `.devin/hooks.v1.json` symlinks as foreign configuration; never replace or remove them through atomic-write or cleanup paths.
- Devin hook docs are installed with the local CLI at `share/devin/docs/extensibility/hooks/overview.mdx`; verify behavior against that version and, when practical, a real CLI hook invocation.
