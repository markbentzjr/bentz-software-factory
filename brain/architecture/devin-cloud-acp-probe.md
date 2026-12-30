# Devin Cloud ACP Probe

## Cloud `session/list` evidence (2026-12-30)

After v2 initialize, `session/list` with `_meta: {"cognition.ai/archivedStatus":"ALL"}` returns `{"sessions":[...]}` without a next cursor in the tested account. Each session includes rich `_meta` fields such as `cognition.ai/url`, `orgId`, `sessionStatus`, `sessionLifecycle`, `isArchived`, `statusEnum`, `statusReason`, `finishedOutcome`, `inputDisabledReason`, `currentActivity`, `sessionOrigin`, `sessionTags`, `sessionRepos`, `snapshotId`, and timestamps. This is useful for recovery and status reconciliation. `session/list` is read-only per the vendored ACP v2 schema.
